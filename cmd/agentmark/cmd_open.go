package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

const (
	openUsage       = "agentmark open [--print]"
	browserLinkLine = "Open your session in the browser: %s\n"
	linkLifetime    = "The link works once, within 10 minutes. Run `agentmark open` for a new one."
	pairedLine      = "Your browser is signed in and shows your session."
)

var errNoBrowser = errors.New("no browser available")

type browserLauncher func(url string) error

var (
	launchBrowser browserLauncher = openInBrowser
	getenv                        = os.Getenv
)

func init() {
	clicmd.Register(clicmd.Command{Name: "open", Summary: "Sign in on the web and open your session in the browser: " + openUsage, Run: runOpen})
}

func runOpen(ctx context.Context, env *clicmd.Env, args []string) error {
	flags := flag.NewFlagSet("open", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	printOnly := flags.Bool("print", false, "print the sign-in link instead of opening a browser")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: " + openUsage)
	}
	c, err := authedClient(env)
	if err != nil {
		return err
	}
	signin, err := c.OpenWeb(ctx, "")
	if err != nil {
		return explain(err)
	}
	if !*printOnly && launchBrowser(signin.SigninURL) == nil {
		fmt.Fprintln(env.Stdout, "Opening your session in the browser…")
		fmt.Fprintln(env.Stdout, "If nothing opens, run `agentmark open --print` and paste the link into your browser.")
		return nil
	}
	fmt.Fprintf(env.Stdout, browserLinkLine, signin.SigninURL)
	fmt.Fprintln(env.Stdout, linkLifetime)
	return nil
}

func printBrowserLink(ctx context.Context, env *clicmd.Env, c *client.Client, pair string) {
	signin, err := c.OpenWeb(ctx, pair)
	if err != nil || signin.SigninURL == "" {
		return
	}
	if signin.Paired {
		fmt.Fprintln(env.Stdout, pairedLine)
	}
	fmt.Fprintf(env.Stdout, browserLinkLine, signin.SigninURL)
}

func openInBrowser(url string) error {
	name, args, ok := browserCommand(runtime.GOOS, getenv)
	if !ok {
		return errNoBrowser
	}
	cmd := exec.Command(name, append(args, url)...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func browserCommand(goos string, lookup func(string) string) (string, []string, bool) {
	switch goos {
	case "darwin":
		return "open", nil, true
	case "windows":
		return "cmd", []string{"/c", "start", ""}, true
	}
	if lookup("DISPLAY") == "" && lookup("WAYLAND_DISPLAY") == "" {
		return "", nil, false
	}
	if _, err := exec.LookPath("xdg-open"); err != nil {
		return "", nil, false
	}
	return "xdg-open", nil, true
}
