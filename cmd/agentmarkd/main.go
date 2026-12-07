package main

import (
	"fmt"
	"os"

	"github.com/Barney241/agentmark/internal/core"
)

var version = "dev"

func main() {
	app, err := core.NewServer(version, os.Getenv, os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := app.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
