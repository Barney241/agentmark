package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"

	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

const deleteWord = "DELETE"

func init() {
	clicmd.Register(clicmd.Command{Name: "delete", Summary: "Delete your data for this session (you cannot join it again)", Run: runDelete})
}

func runDelete(ctx context.Context, env *clicmd.Env, args []string) error {
	flags := flag.NewFlagSet("delete", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	confirm := flags.String("confirm", "", `pass "DELETE" to skip the prompt`)
	if err := flags.Parse(args); err != nil {
		return err
	}
	c, err := authedClient(env)
	if err != nil {
		return err
	}
	if *confirm == "" {
		fmt.Fprintln(env.Stdout, "This removes your devices, submissions, results, report and leaderboard row.")
		fmt.Fprintln(env.Stdout, "Your roster row stays blocked, so you cannot join this session again.")
		if *confirm, err = newPrompter(env).ask("Type DELETE to confirm: "); err != nil {
			return err
		}
	}
	if *confirm != deleteWord {
		return errors.New("not confirmed; nothing was deleted")
	}
	if err := c.DeleteMe(ctx); err != nil {
		return explain(err)
	}
	if err := os.Remove(env.ConfigPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	fmt.Fprintln(env.Stdout, "Deletion queued; the server removes your data within 1 hour. Local config removed.")
	return nil
}
