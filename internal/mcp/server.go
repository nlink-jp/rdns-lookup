// Package mcp serves rdns-lookup's index lookups as Model Context Protocol
// tools over stdio. The protocol — both eras, framing, versions, cancellation —
// is nlink-jp/mcp's (organization ADR-030, ADR-0001); the tool conventions —
// argument decoding, structured errors, results, serving — are
// nlink-jp/mcptool's (organization ADR-031, ADR-0002). This package holds the
// tools, their schemas and their error codes.
package mcp

import (
	"github.com/nlink-jp/mcptool"

	"github.com/nlink-jp/rdns-lookup/internal/config"
	"github.com/nlink-jp/rdns-lookup/internal/engine"
)

// server holds the shared lookup engine and the configuration cache_status
// reports; every lookup goes through the engine, so MCP and CLI behaviour
// cannot diverge.
type server struct {
	e   *engine.Engine
	cfg *config.Config
}

// New returns the MCP server for e, its tools registered in their listed
// order. Serve it with mcptool/serve's Run.
func New(e *engine.Engine, cfg *config.Config, version string) (*mcptool.Server, error) {
	s := &server{e: e, cfg: cfg}
	ms, err := mcptool.New(mcptool.Info{Name: "rdns-lookup", Version: version, Instructions: Instructions}, mcptool.Options{})
	if err != nil {
		return nil, err
	}
	if err := s.register(ms); err != nil {
		return nil, err
	}
	return ms, nil
}
