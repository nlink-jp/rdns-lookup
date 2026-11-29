package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nlink-jp/rdns-lookup/internal/thc"
)

// recordingFetcher records each request and answers with page.
type recordingFetcher struct {
	mu   sync.Mutex
	reqs []thc.Request
	page *thc.Page
}

func (f *recordingFetcher) Fetch(r thc.Request) (*thc.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r)
	p := *f.page
	return &p, nil
}

// all, refresh and the filters reach the index; records come back sorted.
func TestTheArgumentsReachTheIndex(t *testing.T) {
	f := &recordingFetcher{page: pageWith("b.example.com", "a.example.com")}
	e, cfg := newServer(t, f)
	cl := open(t, e, cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := cl.CallTool(ctx, "lookup_rdns", map[string]any{"ip_address": "1.1.1.1", "tld": []string{"рф"}, "apex_domain": "Example.COM"}, nil)
	if err != nil || res.IsError {
		t.Fatalf("lookup_rdns: %v %+v", err, res)
	}
	var block struct{ Text string }
	_ = json.Unmarshal(res.Content[0], &block)
	if i, j := strings.Index(block.Text, "a.example.com"), strings.Index(block.Text, "b.example.com"); i < 0 || j < i {
		t.Errorf("records are not sorted: %s", block.Text)
	}
	if len(f.reqs) != 1 || strings.Join(f.reqs[0].TLDs, ",") != "xn--p1ai" || f.reqs[0].ApexDomain != "example.com" {
		t.Errorf("sent %+v", f.reqs)
	}
	// A second identical call is the cache's; refresh asks again.
	if _, err := cl.CallTool(ctx, "lookup_rdns", map[string]any{"ip_address": "1.1.1.1", "tld": []string{"рф"}, "apex_domain": "Example.COM"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.CallTool(ctx, "lookup_rdns", map[string]any{"ip_address": "1.1.1.1", "tld": []string{"рф"}, "apex_domain": "Example.COM", "refresh": true}, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 2 {
		t.Errorf("%d requests after a cached call and a refresh, want 2", len(f.reqs))
	}
	// all asks for the ceiling.
	if _, err := cl.CallTool(ctx, "lookup_subdomains", map[string]any{"domain": "example.com", "all": true}, nil); err != nil {
		t.Fatal(err)
	}
	if last := f.reqs[len(f.reqs)-1]; last.Kind != thc.KindSubdomains || last.Limit != cfg.MaxAll {
		t.Errorf("all: sent %+v, want limit %d", last, cfg.MaxAll)
	}
}
