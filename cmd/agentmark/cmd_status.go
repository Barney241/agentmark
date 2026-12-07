package main

import "github.com/Barney241/agentmark/internal/registry/clicmd"

func init() {
	clicmd.Register(clicmd.Command{Name: "status", Summary: "Show the deadline, task states and interrupts", Run: notImplemented})
}
