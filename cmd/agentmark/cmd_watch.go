package main

import "github.com/Barney241/agentmark/internal/registry/clicmd"

func init() {
	clicmd.Register(clicmd.Command{Name: "watch", Summary: "Stream live metrics to the server while you work", Run: notImplemented})
}
