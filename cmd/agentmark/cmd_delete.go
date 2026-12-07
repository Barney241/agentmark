package main

import "github.com/Barney241/agentmark/internal/registry/clicmd"

func init() {
	clicmd.Register(clicmd.Command{Name: "delete", Summary: "Delete your data from the server and tombstone your roster row", Run: notImplemented})
}
