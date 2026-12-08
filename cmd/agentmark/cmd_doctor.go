package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/guide"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
	"github.com/Barney241/agentmark/internal/toolchain"
)

func init() {
	clicmd.Register(clicmd.Command{Name: "doctor", Summary: "Check that this machine has the tools your session needs", Run: runDoctor})
}

type toolList struct {
	heading      string
	requirements []toolchain.Requirement
	joined       bool
}

func runDoctor(ctx context.Context, env *clicmd.Env, args []string) error {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	if err := flags.Parse(args); err != nil {
		return err
	}
	list := doctorList(ctx, env)
	check := checkTools(ctx, hostSystem(), list.requirements)
	return reportDoctor(env.Stdout, list, check)
}

func doctorList(ctx context.Context, env *clicmd.Env) toolList {
	notJoined := toolList{heading: "Not joined yet: checking git and the tools agentmark tasks usually need.", requirements: toolchain.NotJoined()}
	c, err := authedClient(env)
	if errors.Is(err, client.ErrNotJoined) {
		return notJoined
	}
	if err != nil {
		notJoined.heading = fmt.Sprintf("Could not use your agentmark config (%v); checking the tools agentmark tasks usually need.", err)
		return notJoined
	}
	state, err := c.Session(ctx)
	if err != nil {
		notJoined.heading = fmt.Sprintf("Could not read your session (%v); checking the tools agentmark tasks usually need.", explain(err))
		return notJoined
	}
	requirements := state.Requirements
	if len(requirements) == 0 {
		requirements = toolchain.NotJoined()
	}
	return toolList{heading: "Checking the tools " + sessionLabel(state.Session) + " needs:", requirements: requirements, joined: true}
}

func reportDoctor(w io.Writer, list toolList, check toolCheck) error {
	fmt.Fprintln(w, list.heading)
	check.writeLines(w)
	fmt.Fprintf(w, "  "+toolColumn, "logs", client.SearchedLine(check.transcripts))
	fmt.Fprintln(w, "            "+guide.Plain(guide.Transcripts))
	check.writeFixes(w)
	problems := check.problems()
	if len(problems) > 0 {
		fmt.Fprintln(w, "\nFix these, then run `agentmark doctor` again.")
		return fmt.Errorf("%d of %d tools missing or too old", len(problems), len(check.results))
	}
	if list.joined {
		fmt.Fprintln(w, "\nYour machine is ready. Run `agentmark start` when the organizer says go.")
	} else {
		fmt.Fprintln(w, "\nYour machine is ready. Join with the command from the join page.")
	}
	return nil
}
