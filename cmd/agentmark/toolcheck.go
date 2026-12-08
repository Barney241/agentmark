package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/Barney241/agentmark/internal/discover"
	"github.com/Barney241/agentmark/internal/guide"
	"github.com/Barney241/agentmark/internal/toolchain"
)

var hostSystem = toolchain.Host

const toolColumn = "%-9s %s\n"

var transcriptFolders = func() []string { return discover.NewScanner().Present(nil) }

type toolCheck struct {
	system      toolchain.System
	results     []toolchain.Result
	agents      []string
	transcripts []string
}

func checkTools(ctx context.Context, system toolchain.System, requirements []toolchain.Requirement) toolCheck {
	return toolCheck{system: system, results: system.Check(ctx, requirements), agents: system.FoundAgents(), transcripts: transcriptFolders()}
}

func (c toolCheck) problems() []toolchain.Result {
	var problems []toolchain.Result
	for _, result := range c.results {
		if result.Problem() {
			problems = append(problems, result)
		}
	}
	return problems
}

func (c toolCheck) writeLines(w io.Writer) {
	for _, result := range c.results {
		fmt.Fprintf(w, "  "+toolColumn, result.State, describeResult(result))
	}
	if len(c.agents) == 0 {
		fmt.Fprintf(w, "  "+toolColumn, "agent", "no Claude Code, Codex or Cursor command found")
		fmt.Fprintln(w, "            "+guide.Plain(guide.AgentAdvice))
		return
	}
	fmt.Fprintf(w, "  "+toolColumn, "agent", strings.Join(c.agents, ", ")+" found")
}

func describeResult(result toolchain.Result) string {
	text := result.Requirement.Tool
	if result.Found != "" {
		text += " " + result.Found
	}
	if result.Requirement.MinVersion != "" && result.State != toolchain.Found {
		text += " (needs " + result.Requirement.Wanted() + ")"
	}
	return text
}

func (c toolCheck) writeFixes(w io.Writer) {
	problems := c.problems()
	if len(problems) == 0 {
		return
	}
	fmt.Fprintf(w, "\nHow to fix on %s:\n", platformName(c.system.Platform))
	hints := make([]toolchain.Hint, 0, len(problems))
	for _, problem := range problems {
		hints = append(hints, toolchain.HintOn(problem.Requirement, c.system.Arch))
	}
	if c.system.Platform == toolchain.NixOS {
		writeNixSetup(w, toolchain.NixPackages(hints))
	}
	for _, hint := range hints {
		fmt.Fprintf(w, "  %s (%s):\n", hint.Name, hint.Wanted)
		for _, step := range hint.For(c.system.Platform) {
			fmt.Fprintln(w, "    "+step.Text)
			if step.Command != "" {
				fmt.Fprintln(w, "      "+step.Command)
			}
		}
	}
}

func writeNixSetup(w io.Writer, packages []string) {
	if len(packages) == 0 {
		return
	}
	fmt.Fprintln(w, "  Everything for this terminal:")
	fmt.Fprintln(w, "    "+toolchain.NixShellCommand(packages))
	fmt.Fprintln(w, "  To keep them, add to environment.systemPackages or home.packages:")
	fmt.Fprintln(w, "    "+toolchain.NixPackageList(packages))
}

func platformName(platform toolchain.Platform) string {
	switch platform {
	case toolchain.MacOS:
		return "macOS"
	case toolchain.NixOS:
		return "NixOS"
	}
	return "Linux"
}
