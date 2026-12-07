package main

import "github.com/Barney241/agentmark/internal/registry/clicmd"

func init() {
	clicmd.Register(clicmd.Command{Name: "mcp", Summary: "Print MCP config snippets for Claude Code, Codex and Cursor", Run: notImplemented})
}
