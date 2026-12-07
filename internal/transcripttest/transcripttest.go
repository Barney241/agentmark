package transcripttest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var Day = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)

func At(clock string) time.Time {
	parsed, err := time.Parse("15:04", clock)
	if err != nil {
		panic(fmt.Sprintf("clock %q: %v", clock, err))
	}
	return Day.Add(time.Duration(parsed.Hour())*time.Hour + time.Duration(parsed.Minute())*time.Minute)
}

func Stamp(ts time.Time) string { return ts.UTC().Format("2006-01-02T15:04:05.000Z") }

type lines struct {
	entries []string
	last    time.Time
}

func (l *lines) add(ts time.Time, entry map[string]any) {
	encoded, err := json.Marshal(entry)
	if err != nil {
		panic(err)
	}
	l.entries = append(l.entries, string(encoded))
	if ts.After(l.last) {
		l.last = ts
	}
}

func (l *lines) Raw(line string) { l.entries = append(l.entries, line) }

func (l *lines) write(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(strings.Join(l.entries, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	if l.last.IsZero() {
		return nil
	}
	return os.Chtimes(path, l.last, l.last)
}

type Claude struct {
	lines
	SessionID string
	AgentID   string
	Cwd       string
	Sidechain bool
}

func NewClaude(sessionID, cwd string) *Claude { return &Claude{SessionID: sessionID, Cwd: cwd} }

func NewClaudeSubagent(sessionID, agentID, cwd string) *Claude {
	return &Claude{SessionID: sessionID, AgentID: agentID, Cwd: cwd, Sidechain: true}
}

func (c *Claude) base(ts time.Time, kind string) map[string]any {
	entry := map[string]any{
		"type": kind, "sessionId": c.SessionID, "cwd": c.Cwd, "timestamp": Stamp(ts),
		"isSidechain": c.Sidechain, "uuid": fmt.Sprintf("u-%d", len(c.entries)),
	}
	if c.AgentID != "" {
		entry["agentId"] = c.AgentID
	}
	return entry
}

func (c *Claude) WithCwd(cwd string) *Claude {
	c.Cwd = cwd
	return c
}

func (c *Claude) User(ts time.Time, text string) *Claude {
	entry := c.base(ts, "user")
	entry["message"] = map[string]any{"role": "user", "content": text}
	c.add(ts, entry)
	return c
}

func Usage(input, cacheWrite5m, cacheWrite1h, cacheRead, output int64, speed string) map[string]any {
	return map[string]any{
		"input_tokens": input, "cache_creation_input_tokens": cacheWrite5m + cacheWrite1h,
		"cache_read_input_tokens": cacheRead, "output_tokens": output,
		"cache_creation": map[string]any{"ephemeral_5m_input_tokens": cacheWrite5m, "ephemeral_1h_input_tokens": cacheWrite1h},
		"service_tier":   "standard", "speed": speed,
	}
}

func Text(text string) map[string]any { return map[string]any{"type": "text", "text": text} }

func ToolUse(id, name string, input any) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}
}

func (c *Claude) Assistant(ts time.Time, messageID, model string, usage map[string]any, blocks ...map[string]any) *Claude {
	entry := c.base(ts, "assistant")
	message := map[string]any{"id": messageID, "role": "assistant", "model": model, "content": blocks}
	if usage != nil {
		message["usage"] = usage
	}
	entry["message"] = message
	entry["effort"] = "medium"
	c.add(ts, entry)
	return c
}

func (c *Claude) ToolResult(ts time.Time, toolUseID, text string, isError bool) *Claude {
	entry := c.base(ts, "user")
	entry["message"] = map[string]any{"role": "user", "content": []map[string]any{
		{"type": "tool_result", "tool_use_id": toolUseID, "content": text, "is_error": isError},
	}}
	c.add(ts, entry)
	return c
}

func (c *Claude) Compact(ts time.Time) *Claude {
	entry := c.base(ts, "system")
	entry["subtype"] = "compact_boundary"
	entry["content"] = "Conversation compacted"
	c.add(ts, entry)
	return c
}

func (c *Claude) Write(path string) error { return c.write(path) }

func ClaudeMainPath(root, slug, sessionID string) string {
	return filepath.Join(root, "projects", slug, sessionID+".jsonl")
}

func ClaudeSubagentPath(root, slug, sessionID, agentID string) string {
	return filepath.Join(root, "projects", slug, sessionID, "subagents", "agent-"+agentID+".jsonl")
}

func WriteSubagentMeta(transcriptPath, toolUseID, model, effort string) error {
	meta, err := json.Marshal(map[string]any{"agentType": "general-purpose", "toolUseId": toolUseID, "model": model, "effort": effort})
	if err != nil {
		return err
	}
	return os.WriteFile(strings.TrimSuffix(transcriptPath, ".jsonl")+".meta.json", meta, 0o644)
}

type Codex struct {
	lines
	ID string
}

func NewCodex(id string) *Codex { return &Codex{ID: id} }

func (c *Codex) entry(ts time.Time, kind string, payload map[string]any) *Codex {
	c.add(ts, map[string]any{"timestamp": Stamp(ts), "type": kind, "payload": payload})
	return c
}

func (c *Codex) Meta(ts time.Time, cwd, originator, parentThread string) *Codex {
	payload := map[string]any{"id": c.ID, "session_id": c.ID, "cwd": cwd, "originator": originator, "cli_version": "0.174.0", "source": "vscode", "model_provider": "openai"}
	if parentThread != "" {
		payload["parent_thread_id"] = parentThread
		payload["source"] = map[string]any{"subagent": map[string]any{"thread_spawn": map[string]any{"parent_thread_id": parentThread, "depth": 1}}}
	}
	return c.entry(ts, "session_meta", payload)
}

func (c *Codex) TurnContext(ts time.Time, cwd, model, effort string) *Codex {
	return c.entry(ts, "turn_context", map[string]any{"cwd": cwd, "model": model, "effort": effort})
}

func (c *Codex) User(ts time.Time, text string) *Codex {
	return c.entry(ts, "response_item", map[string]any{"type": "message", "role": "user", "content": []map[string]any{{"type": "input_text", "text": text}}})
}

func (c *Codex) Assistant(ts time.Time, text string) *Codex {
	return c.entry(ts, "response_item", map[string]any{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": text}}})
}

func CodexTokens(input, cached, output, reasoning int64) map[string]any {
	return map[string]any{
		"input_tokens": input, "cached_input_tokens": cached, "cache_write_input_tokens": 0,
		"output_tokens": output, "reasoning_output_tokens": reasoning, "total_tokens": input + output,
	}
}

func (c *Codex) UsageRecord(ts time.Time, model string, tokens map[string]any) *Codex {
	return c.entry(ts, "token_usage_record", map[string]any{"thread_id": c.ID, "model": model, "usage": tokens})
}

func (c *Codex) TokenCount(ts time.Time, last, total map[string]any) *Codex {
	return c.entry(ts, "event_msg", map[string]any{"type": "token_count", "info": map[string]any{"last_token_usage": last, "total_token_usage": total}})
}

func (c *Codex) FunctionCall(ts time.Time, name, callID string, arguments any) *Codex {
	encoded, err := json.Marshal(arguments)
	if err != nil {
		panic(err)
	}
	return c.entry(ts, "response_item", map[string]any{"type": "function_call", "name": name, "call_id": callID, "arguments": string(encoded)})
}

func (c *Codex) CustomCall(ts time.Time, name, callID, input string) *Codex {
	return c.entry(ts, "response_item", map[string]any{"type": "custom_tool_call", "name": name, "call_id": callID, "input": input})
}

func (c *Codex) Output(ts time.Time, callID, text string) *Codex {
	return c.entry(ts, "response_item", map[string]any{"type": "function_call_output", "call_id": callID, "output": text})
}

func (c *Codex) Compacted(ts time.Time) *Codex {
	c.add(ts, map[string]any{"timestamp": Stamp(ts), "type": "compacted", "payload": map[string]any{"message": ""}})
	return c
}

func (c *Codex) InheritedCompaction(ts time.Time) *Codex {
	return c.entry(ts, "response_item", map[string]any{"type": "compaction", "encrypted_content": "opaque"})
}

func (c *Codex) Write(path string) error { return c.write(path) }

func CodexPath(root string, start time.Time, id string) string {
	return filepath.Join(root, "sessions", start.Format("2006"), start.Format("01"), start.Format("02"),
		"rollout-"+start.Format("2006-01-02T15-04-05")+"-"+id+".jsonl")
}

type Cursor struct{ lines }

func NewCursor() *Cursor { return &Cursor{} }

func (c *Cursor) Message(ts time.Time, role, text string) *Cursor {
	c.add(ts, map[string]any{"role": role, "timestamp": Stamp(ts), "message": map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}})
	return c
}

func (c *Cursor) Write(path string) error { return c.write(path) }

func CursorPath(home, slug, name string) string {
	return filepath.Join(home, ".cursor", "projects", slug, "agent-transcripts", name)
}

func git(dir string, args ...string) (string, error) {
	command := exec.Command("git", append([]string{"-C", dir}, args...)...)
	command.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.com",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.com",
	)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimSpace(string(out)), nil
}

func NewRepo(t testing.TB, dir, marker string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(marker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-q", "-m", "root " + marker}} {
		if _, err := git(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	root, err := git(dir, "rev-list", "--max-parents=0", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func AddWorktree(t testing.TB, repo, dir string) {
	t.Helper()
	if _, err := git(repo, "worktree", "add", "-q", "-b", "wt-"+filepath.Base(dir), dir); err != nil {
		t.Fatal(err)
	}
}

func Clone(t testing.TB, repo, dir string) {
	t.Helper()
	if _, err := git(filepath.Dir(dir), "clone", "-q", repo, dir); err != nil {
		t.Fatal(err)
	}
}
