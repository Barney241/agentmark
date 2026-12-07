package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/Barney241/agentmark/internal/cliconfig"
	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

func init() {
	clicmd.Register(clicmd.Command{Name: "join", Summary: "Join a session: agentmark join [--server URL] [--email E] CODE", Run: runJoin})
}

func runJoin(ctx context.Context, env *clicmd.Env, args []string) error {
	flags := flag.NewFlagSet("join", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	server := flags.String("server", "", "agentmark server URL")
	email := flags.String("email", "", "your roster email (prompted when omitted)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: agentmark join [--server URL] [--email E] CODE")
	}
	code := strings.ToUpper(strings.TrimSpace(flags.Arg(0)))
	if *server != "" {
		env.Server = strings.TrimRight(*server, "/")
		if err := requireSupportedCLI(ctx, env); err != nil {
			return err
		}
	}
	if env.Server == "" {
		return errors.New("pass the server URL the organizer gave you: agentmark join --server URL " + code)
	}
	if joined, err := alreadyJoined(ctx, env, code); err != nil || joined {
		return err
	}
	if *email == "" {
		answer, err := newPrompter(env).ask("Email: ")
		if err != nil {
			return err
		}
		*email = answer
	}
	result, err := client.New(env.Server, "", env.Version).Join(ctx, code, *email, deviceName())
	if err != nil {
		return err
	}
	if result.LinkRequired {
		fmt.Fprintln(env.Stdout, "This roster row is already claimed on another device.")
		fmt.Fprintln(env.Stdout, "Run `agentmark link` on that device and then `agentmark link <code>` here,")
		fmt.Fprintln(env.Stdout, "or ask the organizer to approve this device and run join again.")
		return nil
	}
	env.Config.Server = env.Server
	env.Config.DeviceToken = result.DeviceToken
	env.Config.DeviceName = deviceName()
	env.Config.SessionCode = result.Session.Code
	if err := cliconfig.Save(env.ConfigPath, env.Config); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Joined %s as %s\nRun `agentmark start` when you are ready.\n", sessionLabel(result.Session), sentence(result.Participant.DisplayName))
	return nil
}

func alreadyJoined(ctx context.Context, env *clicmd.Env, code string) (bool, error) {
	if env.Config.DeviceToken == "" || !strings.EqualFold(env.Config.SessionCode, code) {
		return false, nil
	}
	state, err := client.New(env.Server, env.Config.DeviceToken, env.Version).Session(ctx)
	if client.Revoked(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	fmt.Fprintf(env.Stdout, "Already joined as %s\n", sentence(state.Participant.DisplayName))
	return true, nil
}

func sessionLabel(session client.Session) string {
	if session.Title != "" {
		return session.Title + " (" + session.Code + ")"
	}
	return session.Code
}
