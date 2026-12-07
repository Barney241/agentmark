package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/cliconfig"
	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

func init() {
	clicmd.Register(clicmd.Command{Name: "link", Summary: "Link another device: `agentmark link` prints a code, `agentmark link CODE` claims it", Run: runLink})
}

func runLink(ctx context.Context, env *clicmd.Env, args []string) error {
	flags := flag.NewFlagSet("link", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	server := flags.String("server", "", "agentmark server URL (needed on a new device)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *server != "" {
		env.Server = strings.TrimRight(*server, "/")
	}
	switch flags.NArg() {
	case 0:
		return issueLinkCode(ctx, env)
	case 1:
		return claimLinkCode(ctx, env, flags.Arg(0))
	}
	return errors.New("usage: agentmark link [--server URL] [CODE]")
}

func issueLinkCode(ctx context.Context, env *clicmd.Env) error {
	c, err := authedClient(env)
	if err != nil {
		return err
	}
	code, err := c.Link(ctx)
	if err != nil {
		return explain(err)
	}
	minutes := int(time.Until(code.Expires).Round(time.Minute).Minutes())
	if minutes <= 0 {
		minutes = 10
	}
	fmt.Fprintf(env.Stdout, "Link code: %s (one use, valid for %d minutes)\n", code.Code, minutes)
	fmt.Fprintf(env.Stdout, "On the other device run: agentmark link --server %s %s\n", env.Server, code.Code)
	return nil
}

func claimLinkCode(ctx context.Context, env *clicmd.Env, code string) error {
	if env.Server == "" {
		return errors.New("pass the server URL: agentmark link --server URL " + code)
	}
	token, err := client.New(env.Server, "", env.Version).ClaimLink(ctx, code, deviceName())
	if err != nil {
		return err
	}
	state, err := client.New(env.Server, token, env.Version).Session(ctx)
	if err != nil {
		return err
	}
	env.Config.Server = env.Server
	env.Config.DeviceToken = token
	env.Config.DeviceName = deviceName()
	env.Config.SessionCode = state.Session.Code
	if err := cliconfig.Save(env.ConfigPath, env.Config); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Linked this device to %s as %s\n", sessionLabel(state.Session), sentence(state.Participant.DisplayName))
	return nil
}
