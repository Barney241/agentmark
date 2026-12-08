package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

const signoutUsage = "agentmark signout --all"

func init() {
	clicmd.Register(clicmd.Command{Name: "signout", Summary: "Sign out every browser signed in to your session: " + signoutUsage, Run: runSignout})
}

func runSignout(ctx context.Context, env *clicmd.Env, args []string) error {
	flags := flag.NewFlagSet("signout", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	all := flags.Bool("all", false, "end every web session of your participant, on every browser")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if !*all || flags.NArg() != 0 {
		return errors.New("usage: " + signoutUsage)
	}
	c, err := authedClient(env)
	if err != nil {
		return err
	}
	result, err := c.SignOutEverywhere(ctx)
	if err != nil {
		return explain(err)
	}
	fmt.Fprintf(env.Stdout, "Signed out %s. Run `agentmark open` to sign in here again.\n", browserSessions(result.SignedOut))
	return nil
}

func browserSessions(n int) string {
	if n == 1 {
		return "1 browser session"
	}
	return fmt.Sprintf("%d browser sessions", n)
}
