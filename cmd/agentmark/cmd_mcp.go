package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

const mcpServerName = "agentmark"

func init() {
	clicmd.Register(clicmd.Command{Name: "mcp", Summary: "Print MCP config for Claude Code, Codex and Cursor (run inside a task dir)", Run: runMCP})
}

func runMCP(ctx context.Context, env *clicmd.Env, _ []string) error {
	c, err := authedClient(env)
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	local, ok := client.FindLocalTask(ctx, cwd)
	if !ok {
		return errors.New("run this inside a task dir (agentmark-<CODE>/<n>-<task>)")
	}
	result, err := c.Start(ctx, "")
	if err != nil {
		return explain(err)
	}
	for _, task := range result.Tasks {
		if task.AssignmentTaskID == local.Meta.AssignmentTaskID {
			writeMCPSnippets(env.Stdout, task)
			return nil
		}
	}
	return errors.New("this task dir does not belong to your run")
}

func writeMCPSnippets(w io.Writer, task client.StartTask) {
	if len(task.MCP.Tools) == 0 {
		fmt.Fprintf(w, "%s ships no data sources; no MCP setup needed.\n", task.TaskID)
		return
	}
	header := "Bearer " + task.MCP.Token
	fmt.Fprintf(w, "MCP for %s (tools: %s)\n\n", task.TaskID, strings.Join(task.MCP.Tools, ", "))
	fmt.Fprintln(w, "Claude Code:")
	fmt.Fprintf(w, "  claude mcp add --transport http %s %s --header \"Authorization: %s\"\n\n", mcpServerName, task.MCP.URL, header)
	fmt.Fprintln(w, "Codex (~/.codex/config.toml):")
	fmt.Fprintf(w, "  [mcp_servers.%s]\n  url = %q\n  http_headers = { Authorization = %q }\n\n", mcpServerName, task.MCP.URL, header)
	cursor := map[string]any{"mcpServers": map[string]any{mcpServerName: map[string]any{"url": task.MCP.URL, "headers": map[string]string{"Authorization": header}}}}
	encoded, _ := json.MarshalIndent(cursor, "  ", "  ")
	fmt.Fprintln(w, "Cursor (.cursor/mcp.json):")
	fmt.Fprintf(w, "  %s\n", encoded)
}
