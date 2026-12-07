package api

import (
	"fmt"
	"strings"
	"time"
)

var mcpToolsBySource = map[string][]string{
	"tracker": {"tracker_list_tickets", "tracker_get_ticket"},
	"errors":  {"errors_list_incidents", "errors_get_incident"},
	"sql":     {"sql_list_tables", "sql_describe", "sql_query"},
	"docs":    {"docs_search", "docs_get"},
}

const ProtectedPathsNote = "these files are restored before grading; changes to them are discarded"

func MCPTools(sources []string) []string {
	tools := []string{}
	for _, source := range sources {
		tools = append(tools, mcpToolsBySource[source]...)
	}
	return tools
}

type taskDoc struct {
	Brief          string
	TaskToken      string
	MCPURL         string
	MCPToken       string
	Tools          []string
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
	}
	if len(d.ProtectedPaths) > 0 {
		fmt.Fprintf(&b, "Protected files (%s): %s\n", ProtectedPathsNote, strings.Join(d.ProtectedPaths, ", "))
	}
	b.WriteString("Run `agentmark mcp` to print config snippets for Claude Code, Codex and Cursor. Run `agentmark status` for the deadline.\n")
	return b.String()
}

func withInterrupt(doc string, at time.Time, text string) string {
	return strings.TrimRight(doc, "\n") + "\n\n## Update " + at.UTC().Format("15:04 UTC") + "\n\n" + strings.TrimSpace(text) + "\n"
}
