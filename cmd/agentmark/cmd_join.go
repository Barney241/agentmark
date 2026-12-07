package main

import "github.com/Barney241/agentmark/internal/registry/clicmd"

func init() {
	clicmd.Register(clicmd.Command{Name: "join", Summary: "Join a session: agentmark join [--server URL] CODE", Run: notImplemented})
}
