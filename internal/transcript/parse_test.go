package transcript_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/transcript"
	tt "github.com/Barney241/agentmark/internal/transcripttest"
)

func countKind(events []transcript.Event, kind model.EventKind) int {
	n := 0
	for _, event := range events {
		if event.Kind == kind {
			n++
		}
	}
	return n
}

func sumUsage(events []transcript.Event) model.Usage {
	var total model.Usage
	for _, event := range events {
		if event.Usage == nil {
			continue
		}
		total.Input += event.Usage.Input
		total.CacheWrite5m += event.Usage.CacheWrite5m
		total.CacheWrite1h += event.Usage.CacheWrite1h
		total.CacheRead += event.Usage.CacheRead
		total.Output += event.Usage.Output
		total.Reasoning += event.Usage.Reasoning
	}
	return total
}

func writeClaudeSession(t *testing.T, root string) (string, string) {
	t.Helper()
	cwd := "/work/hello-api"
	main := tt.NewClaude("sess-1", cwd).
		User(tt.At("10:00"), "Implement the hello endpoint").
		Assistant(tt.At("10:01"), "msg_1", "claude-sonnet-5-5", tt.Usage(100, 2000, 1000, 5000, 40, "standard"), tt.Text("Looking at the repo.")).
		Assistant(tt.At("10:01"), "msg_1", "claude-sonnet-5-5", tt.Usage(100, 2000, 1000, 5000, 40, "standard"),
			tt.ToolUse("toolu_spawn", "Task", map[string]any{"description": "write tests", "prompt": "add tests"})).
		ToolResult(tt.At("10:05"), "toolu_spawn", "done", false).
		Assistant(tt.At("10:06"), "msg_2", "claude-sonnet-5-5", tt.Usage(10, 0, 0, 8000, 20, "standard"),
			tt.ToolUse("toolu_w", "Write", map[string]any{"file_path": cwd + "/main.go", "content": "package main\n\nfunc main() {}\n"})).
		ToolResult(tt.At("10:06"), "toolu_w", "ok", false).
		Compact(tt.At("10:07")).
		Assistant(tt.At("10:08"), "msg_3", "<synthetic>", nil, tt.Text("No response requested."))
	main.Raw(`{"type":"assistant","message":{"id":`)
	mainPath := tt.ClaudeMainPath(root, "-work-hello-api", "sess-1")
	if err := main.Write(mainPath); err != nil {
		t.Fatal(err)
	}
	sub := tt.NewClaudeSubagent("sess-1", "abc", cwd).
		User(tt.At("10:02"), "add tests").
		Assistant(tt.At("10:03"), "msg_s1", "claude-haiku-5-5", tt.Usage(50, 0, 0, 0, 10, "standard"), tt.Text("done"))
	subPath := tt.ClaudeSubagentPath(root, "-work-hello-api", "sess-1", "abc")
	if err := sub.Write(subPath); err != nil {
		t.Fatal(err)
	}
	if err := tt.WriteSubagentMeta(subPath, "toolu_spawn", "claude-haiku-5-5", "xhigh"); err != nil {
		t.Fatal(err)
	}
	return mainPath, subPath
}

func TestClaudeMainSessionDedupsByMessageID(t *testing.T) {
	mainPath, _ := writeClaudeSession(t, t.TempDir())
	session, err := transcript.ParseFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	if session.Provider != transcript.ProviderClaude || session.SessionID != "sess-1" || session.Subagent {
		t.Fatalf("identity: %+v", session)
	}
	if session.Unreadable != 1 {
		t.Fatalf("unreadable = %d, want 1", session.Unreadable)
	}
	usage := sumUsage(session.Events)
	want := model.Usage{Input: 110, CacheWrite5m: 2000, CacheWrite1h: 1000, CacheRead: 13000, Output: 60}
	if usage != want {
		t.Fatalf("usage = %+v, want %+v", usage, want)
	}
	if got := countKind(session.Events, model.EventToolCall); got != 2 {
		t.Fatalf("tool calls = %d, want 2", got)
	}
	if got := countKind(session.Events, model.EventCompaction); got != 1 {
		t.Fatalf("compactions = %d, want 1", got)
	}
	if got := countKind(session.Events, model.EventUser); got != 1 {
		t.Fatalf("user prompts = %d, want 1", got)
	}
	if !session.HasUsage {
		t.Fatal("HasUsage false")
	}
	for _, m := range session.Models {
		if m == "<synthetic>" {
			t.Fatal("synthetic model recorded")
		}
	}
}

func TestClaudeSubagentReadsMeta(t *testing.T) {
	_, subPath := writeClaudeSession(t, t.TempDir())
	session, err := transcript.ParseFile(subPath)
	if err != nil {
		t.Fatal(err)
	}
	if !session.Subagent || session.ParentSession != "sess-1" || session.SpawnToolUseID != "toolu_spawn" {
		t.Fatalf("subagent identity: %+v", session)
	}
	if session.Effort != "xhigh" {
		t.Fatalf("effort = %q", session.Effort)
	}
}

func TestClaudeFastSpeedIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := tt.NewClaude("s", "/w").Assistant(tt.At("10:00"), "m", "claude-opus-5-5", tt.Usage(1, 0, 0, 0, 1, "fast"), tt.Text("x")).Write(path); err != nil {
		t.Fatal(err)
	}
	session, err := transcript.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range session.Events {
		if event.Usage != nil && event.Usage.Speed != "fast" {
			t.Fatalf("speed = %q", event.Usage.Speed)
		}
	}
}

func writeCodex(t *testing.T, root string) (string, string) {
	t.Helper()
	start := tt.At("11:00")
	parent := tt.NewCodex("thread-parent").
		Meta(start, "/work/orders", "T3 Code", "").
		TurnContext(start, "/work/orders", "gpt-6.2-sol", "high").
		User(tt.At("11:00"), "<environment_context>cwd</environment_context>").
		User(tt.At("11:00"), "Add the orders table").
		InheritedCompaction(tt.At("11:00")).
		Assistant(tt.At("11:01"), "On it").
		UsageRecord(tt.At("11:01"), "gpt-6.2-sol", tt.CodexTokens(1000, 800, 50, 20)).
		TokenCount(tt.At("11:01"), tt.CodexTokens(1000, 800, 50, 20), tt.CodexTokens(1000, 800, 50, 20)).
		FunctionCall(tt.At("11:02"), "shell", "call_1", map[string]any{"command": []string{"go", "test", "./..."}}).
		Output(tt.At("11:02"), "call_1", "Exit code: 1\nFAIL").
		CustomCall(tt.At("11:03"), "apply_patch", "call_2", "*** Begin Patch\n*** Add File: orders.go\n+package orders\n*** End Patch").
		Output(tt.At("11:03"), "call_2", "Exit code: 0").
		Compacted(tt.At("11:04")).
		UsageRecord(tt.At("11:05"), "gpt-6.2-sol", tt.CodexTokens(500, 0, 10, 0))
	parentPath := tt.CodexPath(root, start, "thread-parent")
	if err := parent.Write(parentPath); err != nil {
		t.Fatal(err)
	}
	child := tt.NewCodex("thread-child").
		Meta(tt.At("11:02"), "/work/orders", "T3 Code", "thread-parent").
		TurnContext(tt.At("11:02"), "/work/orders", "gpt-6.2-sol", "medium").
		User(tt.At("11:02"), "review").
		TokenCount(tt.At("11:03"), tt.CodexTokens(300, 100, 5, 0), tt.CodexTokens(300, 100, 5, 0)).
		TokenCount(tt.At("11:03"), tt.CodexTokens(300, 100, 5, 0), tt.CodexTokens(300, 100, 5, 0)).
		TokenCount(tt.At("11:04"), tt.CodexTokens(200, 0, 5, 0), tt.CodexTokens(500, 100, 10, 0))
	childPath := tt.CodexPath(root, tt.At("11:02"), "thread-child")
	if err := child.Write(childPath); err != nil {
		t.Fatal(err)
	}
	return parentPath, childPath
}

func TestCodexUsageRecordsAndCachedInput(t *testing.T) {
	parentPath, _ := writeCodex(t, t.TempDir())
	session, err := transcript.ParseFile(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	if session.Provider != transcript.ProviderCodex || session.Originator != "T3 Code" || session.Subagent {
		t.Fatalf("identity: %+v", session)
	}
	usage := sumUsage(session.Events)
	want := model.Usage{Input: 700, CacheRead: 800, Output: 60, Reasoning: 20}
	if usage != want {
		t.Fatalf("usage = %+v, want %+v", usage, want)
	}
	if got := countKind(session.Events, model.EventCompaction); got != 1 {
		t.Fatalf("compactions = %d, want 1", got)
	}
	if got := countKind(session.Events, model.EventUser); got != 1 {
		t.Fatalf("user prompts = %d, want 1", got)
	}
	failed := 0
	for _, event := range session.Events {
		if event.Kind == model.EventToolResult && event.IsError != nil && *event.IsError {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("failed results = %d, want 1", failed)
	}
	if session.Effort != "high" {
		t.Fatalf("effort = %q", session.Effort)
	}
}

func TestCodexTokenCountFallbackAndParent(t *testing.T) {
	_, childPath := writeCodex(t, t.TempDir())
	session, err := transcript.ParseFile(childPath)
	if err != nil {
		t.Fatal(err)
	}
	if !session.Subagent || session.ParentSession != "thread-parent" {
		t.Fatalf("parent: %+v", session)
	}
	usage := sumUsage(session.Events)
	want := model.Usage{Input: 400, CacheRead: 100, Output: 10}
	if usage != want {
		t.Fatalf("usage = %+v, want %+v", usage, want)
	}
}

func TestCursorIsUnpricedWithoutUsage(t *testing.T) {
	path := tt.CursorPath(t.TempDir(), "work-x", "c1.jsonl")
	if err := tt.NewCursor().Message(tt.At("12:00"), "user", "fix it").Message(tt.At("12:01"), "assistant", "fixed").Write(path); err != nil {
		t.Fatal(err)
	}
	session, err := transcript.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if session.Provider != transcript.ProviderCursor || session.HasUsage {
		t.Fatalf("cursor: %+v", session)
	}
	if countKind(session.Events, model.EventUser) != 1 || countKind(session.Events, model.EventAssistant) != 1 {
		t.Fatalf("events: %+v", session.Events)
	}
}

func TestCursorPlainTextFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".cursor", "projects", "p", "agent-transcripts", "c.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("user: hello\nassistant: hi there\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	session, err := transcript.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if session.Provider != transcript.ProviderCursor || len(session.Events) != 2 {
		t.Fatalf("cursor text: %+v", session)
	}
}
