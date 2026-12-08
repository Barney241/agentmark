package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Barney241/agentmark/internal/cliconfig"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

var (
	version = "dev"
	commit  = ""
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	global := flag.NewFlagSet("agentmark", flag.ContinueOnError)
	global.SetOutput(stderr)
	server := global.String("server", "", "agentmark server URL (saved by join)")
	configPath := global.String("config", "", "config file (default: user config dir)")
	showVersion := global.Bool("version", false, "print the CLI version")
	global.Usage = func() { usage(stderr) }
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, buildLabel(version, commit))
		return 0
	}
	rest := global.Args()
	if len(rest) == 0 {
		usage(stderr)
		return 2
	}
	cmd, ok := clicmd.Lookup(rest[0])
	if !ok {
		fmt.Fprintf(stderr, "agentmark: unknown command %q\n\n", rest[0])
		usage(stderr)
		return 2
	}
	env, err := newEnv(*configPath, *server, stdin, stdout, stderr)
	if err != nil {
		fmt.Fprintln(stderr, "agentmark:", err)
		return 1
	}
	if cmd.Name != versionCommand {
		if err := requireSupportedCLI(ctx, env); err != nil {
			fmt.Fprintln(stderr, "agentmark:", err)
			return 1
		}
	}
	if err := cmd.Run(ctx, env, rest[1:]); err != nil {
		fmt.Fprintf(stderr, "agentmark %s: %v\n", cmd.Name, err)
		return 1
	}
	return 0
}

func newEnv(configPath, server string, stdin io.Reader, stdout, stderr io.Writer) (*clicmd.Env, error) {
	if configPath == "" {
		path, err := cliconfig.DefaultPath()
		if err != nil {
			return nil, err
		}
		configPath = path
	}
	cfg, err := cliconfig.Load(configPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", configPath, err)
	}
	if server == "" {
		server = cfg.Server
	}
	return &clicmd.Env{
		Version:    version,
		Server:     strings.TrimRight(server, "/"),
		Config:     cfg,
		ConfigPath: configPath,
		Stdin:      stdin,
		Stdout:     stdout,
		Stderr:     stderr,
	}, nil
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: agentmark [--server URL] [--config FILE] [--version] <command> [args]")
	fmt.Fprintln(w, "\ncommands:")
	for _, cmd := range clicmd.All() {
		fmt.Fprintf(w, "  %-8s %s\n", cmd.Name, cmd.Summary)
	}
}

func buildLabel(version, commit string) string {
	if commit == "" {
		return version
	}
	return version + " (" + commit + ")"
}
