package main

import "github.com/Barney241/agentmark/internal/registry/clicmd"

func init() {
	clicmd.Register(clicmd.Command{Name: "link", Summary: "Print a link code, or claim one on a new device: agentmark link [CODE]", Run: notImplemented})
}
