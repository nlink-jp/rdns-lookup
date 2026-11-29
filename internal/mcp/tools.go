package mcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/nlink-jp/mcptool"

	"github.com/nlink-jp/rdns-lookup/internal/engine"
	"github.com/nlink-jp/rdns-lookup/internal/query"
	"github.com/nlink-jp/rdns-lookup/internal/thc"
)

// usageMarkdown is the operating manual returned by the get_usage tool. Its
// coherence with the real tools and error codes is pinned by usage_test.go.
//
//go:embed usage.md
var usageMarkdown string

// Instructions is the hint a client receives when it opens the server (the
// MCP `instructions` field, in initialize or server/discover) that makes
// get_usage discoverable and steers clients away from common errors.
const Instructions = "rdns-lookup queries the free DNS index at ip.thc.org for the relationships around an " +
	"IP or a domain: lookup_rdns gives the domains associated with an address or octet-boundary block, " +
	"lookup_subdomains enumerates a domain's subdomains, and lookup_cnames finds the domains that CNAME to " +
	"a domain. It reads a third-party index, so no packet reaches the target under investigation — prefer it " +
	"as the opening move, before anything that resolves. Note that its rdns data is not PTR: it aggregates " +
	"PTR names, domains whose A records point at the address, and Certificate Transparency names. Always " +
	"read `truncated` and `matching_records` before concluding a set is complete. Every record retrieved is " +
	"returned inline, so `limit` is what bounds the response — ask for what you can hold. Tool errors are " +
	"structured JSON ({code, message}). Call " +
	"get_usage for the full tool reference and error-recovery table. No credentials are required."

// closeSchemas sets additionalProperties:false on every tool's top-level input
// schema, as organization ADR-021 §10 requires, so a client validating
// arguments against the schema refuses a mistyped parameter instead of sending
// it on.
//
// It is a pass over the finished list rather than a helper each schema has to
// call, so a tool added later as a plain literal cannot forget it — the rule is
// enforced by the one place every schema goes through, not by authors
// remembering. Only the top level is touched; a nested object that deliberately
// accepts free-form keys keeps whatever it declares.
//
// The schema binds validating clients only; decodeArgs below is what refuses
// an unknown argument that reaches this server anyway. ADR-021 §4 requires
// both halves, and this one is the declaration.
func closeSchemas(defs []map[string]any) []map[string]any {
	for _, def := range defs {
		if schema, ok := def["inputSchema"].(map[string]any); ok {
			schema["additionalProperties"] = false
		}
	}
	return defs
}

// toolsList returns the advertised tool set with JSON Schema for each input.
func toolsList() []map[string]any {
	limitProp := map[string]any{
		"type":        "integer",
		"description": "Records to retrieve (default 100, the cost of one upstream request). Every record retrieved comes back inline, so this also bounds the size of the response.",
	}
	allProp := map[string]any{
		"type":        "boolean",
		"description": "Retrieve up to the ceiling (50000). Costs more upstream budget; check `truncated` in the result.",
	}
	return closeSchemas([]map[string]any{
		{
			"name":        "get_usage",
			"description": "Return this server's operating manual (markdown): the tools, the result schema, and the error-recovery table. Call it once before first use.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name": "lookup_rdns",
			"description": "Domains associated with an IP address or octet-boundary CIDR block (/8, /16, /24, /32). " +
				"This is an aggregate index — PTR names, domains whose A records point at the address, and " +
				"Certificate Transparency names — not a PTR lookup, so it answers \"what else is hosted here\". " +
				"No packet reaches the address.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"ip_address"},
				"properties": map[string]any{
					"ip_address":  map[string]any{"type": "string", "description": "IP address, or a CIDR block on an octet boundary (e.g. 142.251.43.0/24). Other prefix lengths are rejected upstream."},
					"limit":       limitProp,
					"all":         allProp,
					"tld":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "TLD filter (e.g. [\"com\"]). Single addresses only — upstream ignores it for blocks, so passing it with a block is an error."},
					"apex_domain": map[string]any{"type": "string", "description": "Apex-domain filter (e.g. example.com). Single addresses only, same reason as tld."},
					"refresh":     map[string]any{"type": "boolean", "description": "Bypass the local cache and re-query."},
				},
			},
		},
		{
			"name":        "lookup_subdomains",
			"description": "Subdomains of a domain, from the same index. Each record carries the date it was last seen, which is the freshness signal. No packet reaches the domain.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"domain"},
				"properties": map[string]any{
					"domain":  map[string]any{"type": "string", "description": "Domain name (IDN ok), e.g. github.com."},
					"limit":   limitProp,
					"all":     allProp,
					"refresh": map[string]any{"type": "boolean", "description": "Bypass the local cache and re-query."},
				},
			},
		},
		{
			"name":        "lookup_cnames",
			"description": "Domains that point a CNAME at the given target domain — the reverse direction of an ordinary CNAME lookup. Useful for finding who depends on a hosting target. No packet reaches the domain.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"target_domain"},
				"properties": map[string]any{
					"target_domain": map[string]any{"type": "string", "description": "Target domain to search CNAMEs for, e.g. github.io."},
					"limit":         limitProp,
					"all":           allProp,
					"refresh":       map[string]any{"type": "boolean", "description": "Bypass the local cache and re-query."},
				},
			},
		},
		{
			"name":        "cache_status",
			"description": "Report the local result-cache state: entry count, TTL, and the default and ceiling record limits.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
	})
}

// register adds every tool of toolsList to ms, in order, each with its
// arguments decoded by mcptool before the handler runs (ADR-0002). The engine
// takes no context: a cancelled call still runs its lookup to the end, and
// the module drops the answer.
func (s *server) register(ms *mcptool.Server) error {
	handlers := map[string]func(t mcptool.Tool) error{
		"get_usage": func(t mcptool.Tool) error {
			return mcptool.AddNoArgs(ms, t, func(context.Context) (any, error) { return mcptool.Text(usageMarkdown), nil })
		},
		"lookup_rdns": func(t mcptool.Tool) error {
			return mcptool.Add(ms, t, func(_ context.Context, a rdnsArgs) (any, error) {
				return s.lookup(thc.KindRDNS, a.IPAddress, "ip_address", a.commonArgs, a.TLD, a.ApexDomain)
			})
		},
		"lookup_subdomains": func(t mcptool.Tool) error {
			return mcptool.Add(ms, t, func(_ context.Context, a subdomainsArgs) (any, error) {
				return s.lookup(thc.KindSubdomains, a.Domain, "domain", a.commonArgs, nil, "")
			})
		},
		"lookup_cnames": func(t mcptool.Tool) error {
			return mcptool.Add(ms, t, func(_ context.Context, a cnamesArgs) (any, error) {
				return s.lookup(thc.KindCNAMEs, a.TargetDomain, "target_domain", a.commonArgs, nil, "")
			})
		},
		"cache_status": func(t mcptool.Tool) error {
			return mcptool.AddNoArgs(ms, t, func(context.Context) (any, error) { return s.toolCacheStatus(), nil })
		},
	}
	for _, def := range toolsList() {
		name, _ := def["name"].(string)
		desc, _ := def["description"].(string)
		schema, err := json.Marshal(def["inputSchema"])
		if err != nil {
			return fmt.Errorf("tool %s: %w", name, err)
		}
		add, ok := handlers[name]
		if !ok {
			return fmt.Errorf("tool %s has no handler", name)
		}
		if err := add(mcptool.Tool{Name: name, Description: desc, InputSchema: schema}); err != nil {
			return fmt.Errorf("tool %s: %w", name, err)
		}
	}
	return nil
}

// argErr is an argument error the handler finds: invalid_arguments naming
// the argument (ADR-0002).
func argErr(name, msg string) error {
	return mcptool.NewError(mcptool.CodeInvalidArguments, msg).With("argument", name)
}

// commonArgs are the arguments all three lookup tools share. They are embedded
// rather than repeated so the three structs below cannot drift apart.
type commonArgs struct {
	Limit   int  `json:"limit"`
	All     bool `json:"all"`
	Refresh bool `json:"refresh"`
}

// The three lookup tools take one argument struct each, holding exactly what
// that tool's schema declares.
//
// This used to be one union struct covering all three. With strict decoding
// that would have kept a hole the schemas do not have: `ip_address` sent to
// lookup_subdomains decodes into a declared field, so the decoder accepts it
// and the tool then ignores it — the same silent-drop this change exists to
// remove, one step in. Splitting the structs lets mcptool enforce each tool's
// own schema instead of a rule written out beside it.
type rdnsArgs struct {
	IPAddress  string   `json:"ip_address"`
	TLD        []string `json:"tld"`
	ApexDomain string   `json:"apex_domain"`
	commonArgs
}

type subdomainsArgs struct {
	Domain string `json:"domain"`
	commonArgs
}

type cnamesArgs struct {
	TargetDomain string `json:"target_domain"`
	commonArgs
}

// lookup runs one lookup tool. target is the value of the argument named
// field. The engine's argument checks are run here first, in its order, so
// that each refusal names the argument it is about; a refusal from the
// upstream index names the target.
func (s *server) lookup(kind thc.Kind, target, field string, common commonArgs, tlds []string, apexDomain string) (any, error) {
	if strings.TrimSpace(target) == "" {
		return nil, argErr(field, "provide '"+field+"'")
	}
	if kind == thc.KindRDNS {
		addr, err := query.ClassifyAddress(target)
		if err != nil {
			return nil, argErr(field, err.Error())
		}
		normTLDs := query.NormalizeTLDs(tlds)
		apex := strings.ToLower(strings.TrimSpace(apexDomain))
		if addr.Block && (len(normTLDs) > 0 || apex != "") {
			name := "tld"
			if len(normTLDs) == 0 {
				name = "apex_domain"
			}
			return nil, argErr(name, fmt.Sprintf("%v: upstream ignores --tld/--apex for block queries; query a single address, or filter the output", query.ErrInvalid))
		}
		if apex != "" {
			if _, derr := query.ClassifyDomain(apex); derr != nil {
				return nil, argErr("apex_domain", fmt.Sprintf("%v: --apex %q is not a valid domain", query.ErrInvalid, apex))
			}
		}
	} else if _, err := query.ClassifyDomain(target); err != nil {
		return nil, argErr(field, err.Error())
	}

	opts := engine.Options{
		Limit:      common.Limit,
		All:        common.All,
		TLDs:       tlds,
		ApexDomain: apexDomain,
		Refresh:    common.Refresh,
	}

	var (
		res *engine.Result
		err error
	)
	switch kind {
	case thc.KindSubdomains:
		res, err = s.e.LookupSubdomains(target, opts)
	case thc.KindCNAMEs:
		res, err = s.e.LookupCNAMEs(target, opts)
	default:
		res, err = s.e.LookupRDNS(target, opts)
	}

	switch {
	case errors.Is(err, engine.ErrNoRecords):
		// Nothing indexed is a real answer, not a failure: return the
		// populated result so the caller sees the provenance and the zero.
	case errors.Is(err, query.ErrInvalid), thc.IsInvalidTarget(err):
		return nil, argErr(field, err.Error())
	case errors.Is(err, thc.ErrRateLimited):
		return nil, mcptool.NewError(CodeRateLimited, err.Error()+": the upstream budget is spent; wait for replenishment (about 0.5 requests/second) and retry")
	case err != nil:
		return nil, mcptool.NewError(CodeNetworkError, err.Error())
	}

	engine.SortRecords(res.Records)
	return res, nil
}

func (s *server) toolCacheStatus() any {
	return map[string]any{
		"cache_dir":     s.cfg.CacheDir,
		"entries":       s.e.Cache.Count(),
		"ttl_hours":     s.cfg.CacheTTL.Hours(),
		"default_limit": s.cfg.DefaultLimit,
		"all_ceiling":   s.cfg.MaxAll,
		"source":        "ip.thc.org",
	}
}
