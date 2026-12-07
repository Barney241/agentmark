package main

import "github.com/Barney241/agentmark/internal/registry/clicmd"

func init() {
	clicmd.Register(clicmd.Command{Name: "start", Summary: "Start the run and clone every task: agentmark start [--track KEY] [--dir DIR]", Run: notImplemented})
}
