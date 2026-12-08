package main

import (
	"fmt"
	"os"

	"github.com/Barney241/agentmark/internal/core"
)

var (
	version = "dev"
	commit  = ""
)

func main() {
	app, err := core.NewServer(version, os.Getenv, os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	app.RootCmd.Version = buildLabel(version, commit)
	if err := app.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func buildLabel(version, commit string) string {
	if commit == "" {
		return version
	}
	return version + " (" + commit + ")"
}
