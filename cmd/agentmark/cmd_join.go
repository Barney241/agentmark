package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"unicode"

	"github.com/Barney241/agentmark/internal/cliconfig"
	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

const (
	joinUsage  = "agentmark join [--server URL] [--name NAME | --email EMAIL] CODE"
	namePrompt = "Your name (shown on the leaderboard): "
)

func init() {
	clicmd.Register(clicmd.Command{Name: "join", Summary: "Join a session with your name: " + joinUsage, Run: runJoin})
}

func runJoin(ctx context.Context, env *clicmd.Env, args []string) error {
	flags := flag.NewFlagSet("join", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	server := flags.String("server", "", "agentmark server URL")
	name := flags.String("name", "", "the name shown on the leaderboard (prompted when neither --name nor --email is given)")
	email := flags.String("email", "", "your roster email, for sessions where the organizer loaded one")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: " + joinUsage)
	}
	if *name != "" && *email != "" {
		return errors.New("pass --name or --email, not both")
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
	if joined, err := alreadyJoined(ctx, env, code, *name); err != nil || joined {
		return err
	}
	request := client.JoinRequest{Code: code, Name: *name, Email: *email, DeviceName: deviceName()}
	if request.Name == "" && request.Email == "" {
		answer, err := newPrompter(env).ask(namePrompt)
		if err != nil {
			return err
		}
		request = withTypedIdentity(request, answer)
	}
	result, err := client.New(env.Server, "", env.Version).Join(ctx, request)
	if err != nil {
		return joinFailure(err)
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
	fmt.Fprintf(env.Stdout, "Joined %s as %s\n", sessionLabel(result.Session), sentence(result.Participant.DisplayName))
	fmt.Fprint(env.Stdout, joinedNext)
	return nil
}

const joinedNext = `What next:
  1. Run ` + "`agentmark doctor`" + ` now to check the tools this session needs.
  2. Wait for the organizer to say go.
  3. Run ` + "`agentmark start`" + `. It downloads your tasks into a new folder and prints what to do.
`

func withTypedIdentity(request client.JoinRequest, answer string) client.JoinRequest {
	if looksLikeEmail(answer) {
		request.Email = answer
	} else {
		request.Name = answer
	}
	return request
}

func looksLikeEmail(value string) bool {
	return strings.Contains(value, "@") && !strings.ContainsFunc(value, unicode.IsSpace)
}

func joinFailure(err error) error {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.Code == client.CodeNameTaken {
		return errors.New(apiErr.Message)
	}
	return err
}

func alreadyJoined(ctx context.Context, env *clicmd.Env, code, requestedName string) (bool, error) {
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
	joinedName := state.Participant.DisplayName
	fmt.Fprintf(env.Stdout, "Already joined as %s\n", sentence(joinedName))
	if requestedName != "" && nameKey(requestedName) != nameKey(joinedName) {
		fmt.Fprintf(env.Stdout, "--name %q was not used: this machine keeps the name it joined with. Ask the organizer if your name needs to change.\n", requestedName)
	}
	return true, nil
}

func nameKey(name string) string {
	return strings.Join(strings.Fields(strings.ToLower(name)), " ")
}

func sessionLabel(session client.Session) string {
	if session.Title != "" {
		return session.Title + " (" + session.Code + ")"
	}
	return session.Code
}
