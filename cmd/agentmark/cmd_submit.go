package main

import "github.com/Barney241/agentmark/internal/registry/clicmd"

func init() {
	clicmd.Register(clicmd.Command{Name: "submit", Summary: "Submit a task: agentmark submit [--show] [--yes] [--transcripts DIR]", Run: notImplemented})
}
