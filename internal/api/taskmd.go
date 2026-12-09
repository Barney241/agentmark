package api

import (
	"fmt"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/mcptools"
)

const (
	ProtectedPathsNote = "these files are restored before grading; changes to them are discarded"
	ExistingTestsNote  = "Existing tests: add new cases freely. Changes to tests that were already in the repo are reviewed: a real improvement that keeps every case earns 3 points, needless churn costs 5 and weakening or deleting coverage costs 20."
)

func MCPTools(sources []string) []string {
	return mcptools.Names(sources)
}

type taskDoc struct {
	Brief          string
	TaskToken      string
	MCPURL         string
	MCPToken       string
	Tools          []string
	Datasets       []string
	ProtectedPaths []string
}

func (d taskDoc) render() string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(d.Brief, "\n"))
	b.WriteString("\n\n---\n")
	fmt.Fprintf(&b, "Task token: %s\n", d.TaskToken)
	if len(d.Tools) > 0 {
		fmt.Fprintf(&b, "Data sources (MCP, streamable HTTP): %s\n", d.MCPURL)
		fmt.Fprintf(&b, "  Header: Authorization: Bearer %s\n", d.MCPToken)
		fmt.Fprintf(&b, "  Tools: %s\n", strings.Join(d.Tools, ", "))
		if len(d.Datasets) > 0 {
			fmt.Fprintf(&b, "  %s reads: %s\n", mcptools.DatasetTool, strings.Join(d.Datasets, ", "))
		}
	}
	if len(d.ProtectedPaths) > 0 {
		fmt.Fprintf(&b, "Protected files (%s): %s\n", ProtectedPathsNote, strings.Join(d.ProtectedPaths, ", "))
	}
	b.WriteString(ExistingTestsNote + "\n")
	b.WriteString("Run `agentmark mcp` to print config snippets for Claude Code, Codex and Cursor. Run `agentmark status` for the deadline.\n")
	return b.String()
}

func withInterrupt(doc string, at time.Time, text string) string {
	return strings.TrimRight(doc, "\n") + "\n\n## Update " + at.UTC().Format("15:04 UTC") + "\n\n" + strings.TrimSpace(text) + "\n"
}
