package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nlink-jp/mcptool"

	"github.com/nlink-jp/rdns-lookup/internal/cache"
	"github.com/nlink-jp/rdns-lookup/internal/config"
	"github.com/nlink-jp/rdns-lookup/internal/engine"
	"github.com/nlink-jp/rdns-lookup/internal/thc"
)

// fakeFetcher replays a fixed page for every request.
type fakeFetcher struct {
	page *thc.Page
	err  error
}

func (f fakeFetcher) Fetch(thc.Request) (*thc.Page, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.page == nil {
		return &thc.Page{Route: thc.RouteJSON, RateLimit: thc.RateLimit{Limit: 250, Remaining: 249, Rate: 0.5}}, nil
	}
	return f.page, nil
}

func newServer(t *testing.T, f engine.Fetcher) (*engine.Engine, *config.Config) {
	t.Helper()
	cfg := &config.Config{
		DefaultLimit: 100,
		MaxAll:       thc.CSVMaxLimit,
		Dedup:        true,
		CacheDir:     t.TempDir(),
		CacheTTL:     24 * time.Hour,
		MinRemaining: 20,
	}
	e := &engine.Engine{
		Cfg:    cfg,
		Cache:  &cache.Store{Dir: cfg.CacheDir},
		Client: f,
		Now:    func() time.Time { return time.Unix(1_800_000_000, 0) },
		Sleep:  func(time.Duration) {},
	}
	return e, cfg
}

func pageWith(domains ...string) *thc.Page {
	recs := make([]thc.Record, 0, len(domains))
	for _, d := range domains {
		recs = append(recs, thc.Record{Domain: d, IPAddress: "1.1.1.1"})
	}
	return &thc.Page{
		Records: recs, MatchingRecords: len(recs), Route: thc.RouteJSON,
		RateLimit: thc.RateLimit{Limit: 250, Remaining: 249, Rate: 0.5},
	}
}

func toolText(t *testing.T, reply map[string]any) (string, bool) {
	t.Helper()
	result, ok := reply["result"].(map[string]any)
	if !ok {
		t.Fatalf("reply has no result: %v", reply)
	}
	content, ok := result["content"].([]any)
	if !ok || len(content) == 0 {
		t.Fatalf("reply has no content: %v", reply)
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	isErr, _ := result["isError"].(bool)
	return text, isErr
}

func req(name, args string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
}

func TestInitialize(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{})
	got := drive(t, e, cfg, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	if len(got) != 1 {
		t.Fatalf("got %d replies, want 1", len(got))
	}
	res := got[0]["result"].(map[string]any)
	info := res["serverInfo"].(map[string]any)
	if info["name"] != "rdns-lookup" {
		t.Errorf("serverInfo.name = %v", info["name"])
	}
	if res["instructions"] != Instructions {
		t.Errorf("instructions = %q, want the package's Instructions", res["instructions"])
	}
}

func TestUnknownTool(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{})
	got := drive(t, e, cfg, req("nope", "{}"))
	errObj := got[0]["error"].(map[string]any)
	if errObj["code"].(float64) != -32602 {
		t.Errorf("code = %v, want -32602", errObj["code"])
	}
}

func TestToolsListAdvertisesEveryTool(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{})
	got := drive(t, e, cfg, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	tools := got[0]["result"].(map[string]any)["tools"].([]any)
	var names []string
	for _, tl := range tools {
		names = append(names, tl.(map[string]any)["name"].(string))
	}
	// In toolsList's order, which is the order a client lists them in.
	want := []string{"get_usage", "lookup_rdns", "lookup_subdomains", "lookup_cnames", "cache_status"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("tools/list = %v, want %v", names, want)
	}
}

func TestGetUsageReturnsManual(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{})
	text, isErr := toolText(t, drive(t, e, cfg, req("get_usage", "{}"))[0])
	if isErr {
		t.Error("get_usage should not be an error")
	}
	if !strings.Contains(text, "rdns-lookup MCP server") {
		t.Errorf("usage text looks wrong: %.80q", text)
	}
}

func TestLookupRDNSInline(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{page: pageWith("a.example.com", "b.example.com")})
	text, isErr := toolText(t, drive(t, e, cfg, req("lookup_rdns", `{"ip_address":"1.1.1.1"}`))[0])
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		t.Fatalf("result is not JSON: %v", err)
	}
	if res["kind"] != "rdns" || res["source"] != "ip.thc.org" {
		t.Errorf("result = %v", res)
	}
	if res["count"].(float64) != 2 {
		t.Errorf("count = %v, want 2", res["count"])
	}
	if _, ok := res["records"]; !ok {
		t.Error("a small result should be inline")
	}
}

func TestLookupSubdomainsAndCNAMEs(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{page: pageWith("a.example.com")})
	for _, tc := range []struct{ tool, args, kind string }{
		{"lookup_subdomains", `{"domain":"example.com"}`, "subdomains"},
		{"lookup_cnames", `{"target_domain":"example.com"}`, "cnames"},
	} {
		text, isErr := toolText(t, drive(t, e, cfg, req(tc.tool, tc.args))[0])
		if isErr {
			t.Fatalf("%s: unexpected error %s", tc.tool, text)
		}
		var res map[string]any
		if err := json.Unmarshal([]byte(text), &res); err != nil {
			t.Fatalf("%s: %v", tc.tool, err)
		}
		if res["kind"] != tc.kind {
			t.Errorf("%s: kind = %v, want %q", tc.tool, res["kind"], tc.kind)
		}
	}
}

func TestInvalidTargetIsStructuredError(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{})
	cl := open(t, e, cfg)
	// A blank target names the argument with the handler's own message.
	for _, c := range []struct{ tool, args, field string }{
		{"lookup_rdns", `{"ip_address":"  "}`, "ip_address"},
		{"lookup_subdomains", `{"domain":""}`, "domain"},
		{"lookup_cnames", `{"target_domain":" "}`, "target_domain"},
	} {
		te := toolErr(t, cl, c.tool, c.args)
		if te.Code != mcptool.CodeInvalidArguments || te.Details["argument"] != c.field || te.Message != "provide '"+c.field+"'" {
			t.Errorf("%s %s: %+v", c.tool, c.args, te)
		}
	}
}

// Every argument the engine refuses is named, with the engine's own message
// whole — the CLI's — so the two surfaces cannot drift apart. Upstream
// ignores filters on a block, so the combination is refused, naming the
// filter given; a malformed apex names apex_domain.
func TestArgumentRefusalsAreTheEngines(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{page: pageWith("a.example.com")})
	cl := open(t, e, cfg)
	for _, c := range []struct {
		tool, args, field string
		engine            func() error
	}{
		{"lookup_rdns", `{"ip_address":"142.251.43.0/25"}`, "ip_address",
			func() error { _, err := e.LookupRDNS("142.251.43.0/25", engine.Options{}); return err }},
		{"lookup_rdns", `{"ip_address":"1.1.1.0/24","tld":["com"]}`, "tld",
			func() error { _, err := e.LookupRDNS("1.1.1.0/24", engine.Options{TLDs: []string{"com"}}); return err }},
		{"lookup_rdns", `{"ip_address":"1.1.1.0/24","apex_domain":"example.com"}`, "apex_domain",
			func() error {
				_, err := e.LookupRDNS("1.1.1.0/24", engine.Options{ApexDomain: "example.com"})
				return err
			}},
		{"lookup_rdns", `{"ip_address":"1.1.1.1","apex_domain":"not a domain"}`, "apex_domain",
			func() error {
				_, err := e.LookupRDNS("1.1.1.1", engine.Options{ApexDomain: "not a domain"})
				return err
			}},
		{"lookup_rdns", `{"ip_address":"1.1.1.1","tld":["c<m"]}`, "tld",
			func() error { _, err := e.LookupRDNS("1.1.1.1", engine.Options{TLDs: []string{"c<m"}}); return err }},
		{"lookup_rdns", `{"ip_address":"1.1.1.1","limit":-1}`, "limit",
			func() error { _, err := e.LookupRDNS("1.1.1.1", engine.Options{Limit: -1}); return err }},
		{"lookup_cnames", `{"target_domain":"example.com","limit":-2}`, "limit",
			func() error { _, err := e.LookupCNAMEs("example.com", engine.Options{Limit: -2}); return err }},
		{"lookup_subdomains", `{"domain":"1.2.3.4"}`, "domain",
			func() error { _, err := e.LookupSubdomains("1.2.3.4", engine.Options{}); return err }},
		{"lookup_cnames", `{"target_domain":"1.2.3.4"}`, "target_domain",
			func() error { _, err := e.LookupCNAMEs("1.2.3.4", engine.Options{}); return err }},
	} {
		want := c.engine()
		if want == nil {
			t.Fatalf("the engine accepted %s", c.args)
		}
		te := toolErr(t, cl, c.tool, c.args)
		if te.Code != mcptool.CodeInvalidArguments || te.Details["argument"] != c.field || te.Message != want.Error() {
			t.Errorf("%s %s: %+v, want invalid_arguments naming %s: %q", c.tool, c.args, te, c.field, want)
		}
	}
}

// Upstream's own refusal of the target (HTTP 406) names the target, with the
// client's message whole.
func TestUpstreamRefusalNamesTheTarget(t *testing.T) {
	refusal := fmt.Errorf("%w: invalid ip", thc.ErrInvalidTarget)
	e, cfg := newServer(t, fakeFetcher{err: refusal})
	te := toolErr(t, open(t, e, cfg), "lookup_rdns", `{"ip_address":"1.1.1.1"}`)
	if te.Code != mcptool.CodeInvalidArguments || te.Details["argument"] != "ip_address" || te.Message != refusal.Error() {
		t.Errorf("an upstream refusal: %+v", te)
	}
}

// Nothing indexed is a real answer about the target, not a failure.
func TestNoRecordsIsNotAnError(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{})
	text, isErr := toolText(t, drive(t, e, cfg, req("lookup_rdns", `{"ip_address":"1.1.1.1"}`))[0])
	if isErr {
		t.Fatalf("an empty index must not be an error: %s", text)
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res["count"].(float64) != 0 {
		t.Errorf("count = %v, want 0", res["count"])
	}
	if res["source"] != "ip.thc.org" {
		t.Error("provenance should survive an empty answer")
	}
}

func TestRateLimitedMapsToItsOwnCode(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{err: thc.ErrRateLimited})
	te := toolErr(t, open(t, e, cfg), "lookup_rdns", `{"ip_address":"1.1.1.1"}`)
	want := thc.ErrRateLimited.Error() + ": the upstream budget is spent; wait for replenishment (about 0.5 requests/second) and retry"
	if te.Code != CodeRateLimited || te.Message != want {
		t.Errorf("rate limited: %+v, want %q", te, want)
	}
}

func TestNetworkErrorCode(t *testing.T) {
	upstream := &thc.APIError{StatusCode: 502, Detail: "bad gateway"}
	e, cfg := newServer(t, fakeFetcher{err: upstream})
	te := toolErr(t, open(t, e, cfg), "lookup_rdns", `{"ip_address":"1.1.1.1"}`)
	_, engErr := e.LookupRDNS("1.1.1.1", engine.Options{Refresh: true})
	if te.Code != CodeNetworkError || engErr == nil || te.Message != engErr.Error() {
		t.Errorf("an upstream failure: %+v, want network_error with the engine's %v", te, engErr)
	}
}

// Every record retrieved comes back inline. The server used to spill a result
// past an inline cap to a caller-supplied workspace_root, which made it unusable
// by a client with no filesystem — and never reached past `limit` anyway, since
// `limit` bounds the upstream fetch itself.
func TestEveryRetrievedRecordIsReturnedInline(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{page: pageWith("a.com", "b.com", "c.com", "d.com", "e.com")})
	text, isErr := toolText(t, drive(t, e, cfg, req("lookup_rdns", `{"ip_address":"1.1.1.1"}`))[0])
	if isErr {
		t.Fatalf("unexpected error: %s", text)
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	records, _ := res["records"].([]any)
	if len(records) != 5 {
		t.Fatalf("got %d records inline, want all 5 that were retrieved", len(records))
	}
	if res["truncated"] == true {
		t.Error("nothing was held back, so the result must not be marked truncated")
	}
	for _, gone := range []string{"records_file", "records_count", "workspace"} {
		if strings.Contains(text, gone) {
			t.Errorf("result still carries %q — file mediation was not removed: %s", gone, text)
		}
	}
}

// `truncated` still means what it always meant: the upstream index held more
// than `limit` retrieved. That is the caller's signal to raise `limit`.
func TestTruncatedStillReportsAnIncompleteUpstreamSet(t *testing.T) {
	page := pageWith("a.com", "b.com")
	page.MatchingRecords = 900
	e, cfg := newServer(t, fakeFetcher{page: page})
	text, _ := toolText(t, drive(t, e, cfg, req("lookup_rdns", `{"ip_address":"1.1.1.1"}`))[0])
	var res map[string]any
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res["truncated"] != true {
		t.Errorf("an incomplete upstream set must stay marked truncated: %v", res)
	}
	if res["matching_records"].(float64) != 900 {
		t.Errorf("matching_records = %v, want the upstream total 900", res["matching_records"])
	}
}

func TestCacheStatus(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{})
	text, isErr := toolText(t, drive(t, e, cfg, req("cache_status", "{}"))[0])
	if isErr {
		t.Fatalf("unexpected error: %s", text)
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res["cache_dir"] != cfg.CacheDir {
		t.Errorf("cache_dir = %v", res["cache_dir"])
	}
	if res["ttl_hours"].(float64) != 24 {
		t.Errorf("ttl_hours = %v, want 24", res["ttl_hours"])
	}
	if res["all_ceiling"].(float64) != float64(thc.CSVMaxLimit) {
		t.Errorf("all_ceiling = %v", res["all_ceiling"])
	}
	if res["source"] != "ip.thc.org" {
		t.Errorf("source = %v", res["source"])
	}
}
