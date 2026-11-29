package mcp

import (
	"testing"

	"github.com/nlink-jp/mcptool"
)

// Org ADR-021 §4, now enforced by mcptool (ADR-0002): every tool refuses an
// argument it does not declare, naming it, before the index is asked.
func TestUnknownArgumentIsRefusedByName(t *testing.T) {
	cases := []struct {
		tool  string
		args  string
		field string
	}{
		{"lookup_rdns", `{"ip_address":"1.1.1.1","limitt":5}`, "limitt"},
		{"lookup_rdns", `{"ip_address":"1.1.1.1","apex":"example.com"}`, "apex"},
		{"lookup_subdomains", `{"domain":"example.com","alll":true}`, "alll"},
		{"lookup_cnames", `{"target_domain":"example.com","refesh":true}`, "refesh"},
		// Each lookup tool decodes its own schema, not a union of all three:
		// `ip_address` is a real field on lookup_rdns and no field at all on
		// the other two, which is what their schemas say.
		{"lookup_subdomains", `{"domain":"example.com","ip_address":"1.1.1.1"}`, "ip_address"},
		{"lookup_cnames", `{"target_domain":"example.com","tld":["com"]}`, "tld"},
		{"cache_status", `{"verbose":true}`, "verbose"},
		{"get_usage", `{"topic":"limits"}`, "topic"},
		// The schema names are lower case; another case is another name.
		{"lookup_rdns", `{"IP_Address":"1.1.1.1"}`, "IP_Address"},
	}
	for _, tc := range cases {
		t.Run(tc.tool+"/"+tc.field, func(t *testing.T) {
			e, cfg := newServer(t, pageFetcher())
			te := toolErr(t, open(t, e, cfg), tc.tool, tc.args)
			if te.Code != mcptool.CodeInvalidArguments || te.Details["argument"] != tc.field {
				t.Errorf("%s: %+v, want invalid_arguments naming %q", tc.tool, te, tc.field)
			}
		})
	}
}

// A wrong-typed argument is refused as malformed, naming it.
func TestMalformedArgumentsAreRefused(t *testing.T) {
	for _, c := range []struct{ tool, args, argument string }{
		{"lookup_rdns", `{"ip_address":1}`, "ip_address"},
		{"lookup_rdns", `{"ip_address":"1.1.1.1","limit":"all"}`, "limit"},
		{"lookup_rdns", `{"ip_address":"1.1.1.1","tld":"com"}`, "tld"},
		{"lookup_cnames", `{"target_domain":"example.com","all":"yes"}`, "all"},
	} {
		e, cfg := newServer(t, pageFetcher())
		te := toolErr(t, open(t, e, cfg), c.tool, c.args)
		if te.Code != mcptool.CodeInvalidArguments || te.Details["argument"] != c.argument {
			t.Errorf("%s %s: %+v, want invalid_arguments naming %q", c.tool, c.args, te, c.argument)
		}
	}
}

// An omitted, empty or null arguments object still means none; a lookup
// without its target is mcptool's missing_argument naming it.
func TestOmittedArgumentsStillMeanNone(t *testing.T) {
	for _, args := range []string{``, `{}`, `null`} {
		e, cfg := newServer(t, pageFetcher())
		if text, isErr := call(t, open(t, e, cfg), "cache_status", args); isErr {
			t.Errorf("cache_status with arguments %q was refused: %s", args, text)
		}
	}
	for tool, field := range map[string]string{"lookup_rdns": "ip_address", "lookup_subdomains": "domain", "lookup_cnames": "target_domain"} {
		e, cfg := newServer(t, pageFetcher())
		te := toolErr(t, open(t, e, cfg), tool, `{}`)
		if te.Code != mcptool.CodeMissingArgument || te.Details["argument"] != field || te.Message != `missing required argument "`+field+`"` {
			t.Errorf("%s with no target: %+v", tool, te)
		}
	}
}

// pageFetcher answers every request with one page holding example.com.
func pageFetcher() fakeFetcher {
	return fakeFetcher{page: pageWith("example.com")}
}
