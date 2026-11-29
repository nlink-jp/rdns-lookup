package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nlink-jp/mcp"
	"github.com/nlink-jp/mcp/client"
	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/tooltest"

	"github.com/nlink-jp/rdns-lookup/internal/config"
	"github.com/nlink-jp/rdns-lookup/internal/engine"
)

// build returns a function that serves e, for mcptool's tooltest (a server
// is served once, so each open builds a fresh one over the same engine).
func build(e *engine.Engine, cfg *config.Config) tooltest.NewServer {
	return func(t testing.TB) *mcptool.Server {
		t.Helper()
		s, err := New(e, cfg, "test-ver")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
}

// open serves e over a pipe and opens it with nlink-jp/mcp's client.
func open(t *testing.T, e *engine.Engine, cfg *config.Config) *client.Client {
	t.Helper()
	return tooltest.Open(t, build(e, cfg))
}

// call runs one tool. args is the arguments' JSON, or "" for none. It
// returns the first content block's text and whether the tool failed.
func call(t *testing.T, cl *client.Client, tool, args string) (string, bool) {
	t.Helper()
	res, err := callErr(t, cl, tool, args)
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("%s: empty content", tool)
	}
	var c struct{ Text string }
	if err := json.Unmarshal(res.Content[0], &c); err != nil {
		t.Fatalf("%s: content: %v", tool, err)
	}
	return c.Text, res.IsError
}

// toolErr runs one tool that must fail and returns its structured error.
func toolErr(t *testing.T, cl *client.Client, tool, args string) *mcptool.Error {
	t.Helper()
	res, err := callErr(t, cl, tool, args)
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	e, ok := tooltest.ToolError(res)
	if !ok {
		t.Fatalf("%s: not a structured tool error: %+v", tool, res)
	}
	return e
}

// callErr runs one tool and returns the protocol error, if any.
func callErr(t *testing.T, cl *client.Client, tool, args string) (*client.ToolResult, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var a any
	if args != "" {
		a = json.RawMessage(args)
	}
	return cl.CallTool(ctx, tool, a, nil)
}

// ADR-030 §7: the server against the three probe clients.
func TestAgainstTheProbeClients(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{page: pageWith("example.com")})
	tooltest.ProbeMatrix(t, build(e, cfg))
}

// ADR-021 §10: no tool returns a path that needs work_dir, and no schema or
// description holds a retired spelling. (Closed schemas are checked when the
// tools are registered.)
func TestTheSchemaContract(t *testing.T) {
	e, cfg := newServer(t, fakeFetcher{page: pageWith("example.com")})
	s, err := New(e, cfg, "test-ver")
	if err != nil {
		t.Fatal(err)
	}
	tooltest.SchemaContract(t, s, tooltest.Contract{})
	if len(s.Tools()) != len(toolsList()) {
		t.Errorf("registered %d tools of %d", len(s.Tools()), len(toolsList()))
	}
}

// drive opens the server over e and answers each request line in the shape a
// JSON-RPC response has: initialize, tools/list and tools/call, or a protocol
// error's code — so the tests written as request lines keep their shape.
func drive(t *testing.T, e *engine.Engine, cfg *config.Config, reqs ...string) []map[string]any {
	t.Helper()
	cl := open(t, e, cfg)
	var resps []map[string]any
	for _, line := range reqs {
		var req struct {
			Method string `json:"method"`
			Params struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			t.Fatalf("request %s: %v", line, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		switch req.Method {
		case "initialize":
			resps = append(resps, map[string]any{"result": map[string]any{
				"serverInfo": map[string]any{"name": cl.Server().Name}, "instructions": cl.Instructions(),
			}})
		case "tools/list":
			list, err := cl.ListTools(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var tools []any
			for _, tl := range list.Tools {
				tools = append(tools, map[string]any{"name": tl.Name})
			}
			resps = append(resps, map[string]any{"result": map[string]any{"tools": tools}})
		case "tools/call":
			var args any
			if len(req.Params.Arguments) > 0 {
				args = req.Params.Arguments
			}
			res, err := cl.CallTool(ctx, req.Params.Name, args, nil)
			var pe *mcp.Error
			switch {
			case errors.As(err, &pe):
				resps = append(resps, map[string]any{"error": map[string]any{"code": float64(pe.Code), "message": pe.Message}})
			case err != nil:
				t.Fatal(err)
			default:
				var c struct{ Text string }
				if len(res.Content) > 0 {
					_ = json.Unmarshal(res.Content[0], &c)
				}
				resps = append(resps, map[string]any{"result": map[string]any{
					"content": []any{map[string]any{"type": "text", "text": c.Text}}, "isError": res.IsError,
				}})
			}
		default:
			t.Fatalf("drive: method %q", req.Method)
		}
		cancel()
	}
	return resps
}
