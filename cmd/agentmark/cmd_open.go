package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

const (
	openUsage       = "agentmark open [--print] [--pair CODE]"
	browserLinkLine = "Open your session in the browser: %s\n"
	linkLifetime    = "The link works once, within 10 minutes. Run `agentmark open` for a new one."
	pairedFormat    = "Signed in the browser that showed you this command (opened %s, %s). If that wasn't your browser, run `agentmark signout --all`."
	pairExpiredLine = "That browser link expired or was already used. Reload the join page and copy the new command, or run `agentmark open`."
	unknownBrowser  = "an unrecognised browser"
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
	pair := flags.String("pair", "", "sign in the browser whose join page showed this pair code")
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
	if code := strings.TrimSpace(*pair); code != "" {
		return pairFromOpen(ctx, env, c, code)
	}
	signin, err := c.OpenWeb(ctx)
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

func pairFromOpen(ctx context.Context, env *clicmd.Env, c *client.Client, code string) error {
	result, err := c.PairBrowser(ctx, code)
	if err != nil {
		return explain(err)
	}
	reportPairing(env, code, result.Paired, result.PairedBrowser)
	return nil
}

func reportPairing(env *clicmd.Env, code string, paired bool, browser *client.PairedBrowser) {
	switch {
	case paired:
		fmt.Fprintln(env.Stdout, pairedMessage(browser))
	case code != "":
		fmt.Fprintln(env.Stdout, pairExpiredLine)
	}
}

func pairedMessage(browser *client.PairedBrowser) string {
	opened, label := "just now", unknownBrowser
	if browser != nil {
		if !browser.OpenedAt.IsZero() {
			opened = browser.OpenedAt.Local().Format("15:04")
		}
		if browser.Browser != "" {
			label = browser.Browser
		}
	}
	return fmt.Sprintf(pairedFormat, opened, label)
}

func printBrowserLink(ctx context.Context, env *clicmd.Env, c *client.Client) {
	signin, err := c.OpenWeb(ctx)
	if err != nil || signin.SigninURL == "" {
		return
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
