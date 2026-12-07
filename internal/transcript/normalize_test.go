package transcript_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/redact"
	"github.com/Barney241/agentmark/internal/transcript"
	tt "github.com/Barney241/agentmark/internal/transcripttest"
)

func parse(t *testing.T, path string) *transcript.Session {
	t.Helper()
	session, err := transcript.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func TestNormalizeLinksSubagentAndSpawn(t *testing.T) {
	mainPath, subPath := writeClaudeSession(t, t.TempDir())
	trajectory, report := transcript.Normalize([]transcript.Source{
		{Session: parse(t, subPath), Match: model.MatchParent},
		{Session: parse(t, mainPath), Match: model.MatchRootCommit},
	}, transcript.Options{TaskID: "hello-api", RootCommit: "abc"})
	if err := transcript.Validate(trajectory); err != nil {
		t.Fatal(err)
	}
	if report.Unreadable != 1 || report.Agents != 2 {
		t.Fatalf("report: %+v", report)
	}
	main, sub := trajectory.Agents[0], trajectory.Agents[1]
	if main.ID != "a1" || main.Kind != model.AgentMain || main.Parent != nil || main.ParentLink != model.ParentNone {
		t.Fatalf("main: %+v", main)
	}
	if sub.Kind != model.AgentSubagent || sub.Parent == nil || *sub.Parent != "a1" || sub.ParentLink != model.ParentNative {
		t.Fatalf("sub: %+v", sub)
	}
	spawned := false
	for _, event := range trajectory.Events {
		if event.Kind == model.EventSpawn && event.Agent == "a1" && event.Child == "a2" {
			spawned = true
		}
	}
	if !spawned {
		t.Fatal("no spawn event for a2")
	}
	for i := 1; i < len(trajectory.Events); i++ {
		if trajectory.Events[i].Seq <= trajectory.Events[i-1].Seq || trajectory.Events[i].TS < trajectory.Events[i-1].TS {
			t.Fatal("events not ordered")
		}
	}
}

func TestAddedLineHashesComputedAfterRedactionBeforeTruncation(t *testing.T) {
	var content strings.Builder
	for i := range 300 {
		content.WriteString("line number ")
		content.WriteString(strings.Repeat("x", 20))
		content.WriteString(" ")
		content.WriteString(string(rune('a' + i%26)))
		content.WriteString(strings.Repeat("y", i%7))
		content.WriteString("\n")
	}
	content.WriteString("token = SUPERSECRETVALUE123\n")
	path := t.TempDir() + "/s.jsonl"
	if err := tt.NewClaude("s", "/w").
		User(tt.At("10:00"), "go").
		Assistant(tt.At("10:01"), "m1", "claude-sonnet-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"),
			tt.ToolUse("t1", "Write", map[string]any{"file_path": "/w/big.txt", "content": content.String()})).
		Write(path); err != nil {
		t.Fatal(err)
	}
	redactor, err := redact.New(redact.Options{Env: []string{"MY_TOKEN=SUPERSECRETVALUE123"}})
	if err != nil {
		t.Fatal(err)
	}
	trajectory, _ := transcript.Normalize([]transcript.Source{{Session: parse(t, path), Match: model.MatchRootCommit}}, transcript.Options{Redactor: redactor})
	var call model.Event
	for _, event := range trajectory.Events {
		if event.Kind == model.EventToolCall {
			call = event
		}
	}
	if len(call.Input) > transcript.MaxToolInputBytes+256 {
		t.Fatalf("input not truncated: %d bytes", len(call.Input))
	}
	if !bytes.Contains(call.Input, []byte("truncated")) {
		t.Fatal("no truncation marker")
	}
	if bytes.Contains(call.Input, []byte("SUPERSECRETVALUE123")) {
		t.Fatal("secret survived")
	}
	redactedLines := strings.Split(redactor.String(content.String()), "\n")
	want := map[string]bool{}
	for _, line := range redactedLines {
		if strings.TrimSpace(line) != "" {
			want[transcript.HashLine(line)] = true
		}
	}
	if len(call.AddedLineHashes) != len(want) {
		t.Fatalf("hashes = %d, want %d", len(call.AddedLineHashes), len(want))
	}
	for _, hash := range call.AddedLineHashes {
		if !want[hash] {
			t.Fatalf("hash %s not from redacted content", hash)
		}
	}
	if want[transcript.HashLine("token = SUPERSECRETVALUE123")] {
		t.Fatal("hash computed before redaction")
	}
}

func TestTrajectoryRoundTrip(t *testing.T) {
	mainPath, subPath := writeClaudeSession(t, t.TempDir())
	trajectory, _ := transcript.Normalize([]transcript.Source{
		{Session: parse(t, mainPath), Match: model.MatchRootCommit},
		{Session: parse(t, subPath), Match: model.MatchParent},
	}, transcript.Options{TaskID: "hello-api"})
	encoded, err := transcript.Encode(trajectory)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := transcript.Read(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(trajectory, decoded) {
		a, _ := json.Marshal(trajectory)
		b, _ := json.Marshal(decoded)
		t.Fatalf("round trip differs:\n%s\n%s", a, b)
	}
}

func TestDecodeRejectsUnknownFieldsAndBadLinks(t *testing.T) {
	cases := map[string]string{
		"unknown field": `{"version":1,"parser_version":"x","assignment_task_id":"","task_id":"t","root_commit":"","agents":[],"events":[],"extra":1}`,
		"bad version":   `{"version":2,"parser_version":"x","assignment_task_id":"","task_id":"t","root_commit":"","agents":[],"events":[]}`,
		"unknown agent": `{"version":1,"parser_version":"x","assignment_task_id":"","task_id":"t","root_commit":"","agents":[],"events":[{"seq":1,"agent":"a9","ts":"2026-12-07T10:00:00.000Z","kind":"user"}]}`,
		"bad kind":      `{"version":1,"parser_version":"x","assignment_task_id":"","task_id":"t","root_commit":"","agents":[{"id":"a1","provider":"claude","harness":"claude-code","kind":"main","parent":null,"parent_link":"none","match":"root_commit","session_id":"s","source_sha256":"","cwd":"","models":[],"unpriced":false,"first_ts":"","last_ts":""}],"events":[{"seq":1,"agent":"a1","ts":"2026-12-07T10:00:00.000Z","kind":"dance"}]}`,
	}
	for name, raw := range cases {
		if _, err := transcript.Decode([]byte(raw)); err == nil {
			t.Errorf("%s: decoded without error", name)
		}
	}
}

func TestTruncateMiddleKeepsHeadAndTail(t *testing.T) {
	text := "HEAD" + strings.Repeat("m", 20000) + "TAIL"
	out := transcript.TruncateMiddle(text, transcript.MaxTextBytes)
	if !strings.HasPrefix(out, "HEAD") || !strings.HasSuffix(out, "TAIL") || !strings.Contains(out, "[truncated") {
		t.Fatalf("truncate: %q…", out[:40])
	}
	if len(out) > transcript.MaxTextBytes+64 {
		t.Fatalf("len = %d", len(out))
	}
	if transcript.TruncateMiddle("short", 100) != "short" {
		t.Fatal("short text changed")
	}
}

func TestMultiTaskSessionSplitsSharedUsage(t *testing.T) {
	path := t.TempDir() + "/s.jsonl"
	if err := tt.NewClaude("s", "/work").
		User(tt.At("10:00"), "do both").
		Assistant(tt.At("10:01"), "m1", "claude-sonnet-5-5", tt.Usage(101, 0, 0, 0, 11, "standard"), tt.Text("planning")).
		Assistant(tt.At("10:02"), "m2", "claude-sonnet-5-5", tt.Usage(10, 0, 0, 0, 1, "standard"),
			tt.ToolUse("t1", "Write", map[string]any{"file_path": "/work/alpha/a.go", "content": "package a\n"})).
		Assistant(tt.At("10:03"), "m3", "claude-sonnet-5-5", tt.Usage(20, 0, 0, 0, 2, "standard"),
			tt.ToolUse("t2", "Write", map[string]any{"file_path": "/work/beta/b.go", "content": "package b\n"})).
		Write(path); err != nil {
		t.Fatal(err)
	}
	attribute := func(_ string, paths []string) string {
		for _, p := range paths {
			switch {
			case strings.HasPrefix(p, "/work/alpha/"):
				return "alpha"
			case strings.HasPrefix(p, "/work/beta/"):
				return "beta"
			}
		}
		return ""
	}
	totals := map[string]model.Usage{}
	for _, task := range []string{"alpha", "beta"} {
		trajectory, report := transcript.Normalize([]transcript.Source{{Session: parse(t, path), Match: model.MatchRootCommit, Tasks: []string{"alpha", "beta"}}},
			transcript.Options{TaskID: task, Attribute: attribute})
		if report.Shared == 0 {
			t.Fatalf("%s: no shared events", task)
		}
		var usage model.Usage
		for _, event := range trajectory.Events {
			if event.Tool == "Write" && !strings.Contains(string(event.Input), task) {
				t.Fatalf("%s got other task's write", task)
			}
			if event.Usage != nil {
				usage.Input += event.Usage.Input
				usage.Output += event.Usage.Output
			}
		}
		totals[task] = usage
	}
	if totals["alpha"].Input+totals["beta"].Input != 101+10+20 {
		t.Fatalf("shared input not split exactly: %+v", totals)
	}
	if totals["alpha"].Input != 51+10 || totals["beta"].Input != 50+20 {
		t.Fatalf("split: %+v", totals)
	}
}

func TestTimeStitchingAcrossProviders(t *testing.T) {
	dir := t.TempDir()
	claudePath := dir + "/c.jsonl"
	if err := tt.NewClaude("c", "/w").
		User(tt.At("10:00"), "lead").
		Assistant(tt.At("10:01"), "m1", "claude-opus-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"), tt.Text("delegating")).
		Assistant(tt.At("10:03"), "m2", "claude-opus-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"), tt.Text("waiting")).
		Assistant(tt.At("10:05"), "m3", "claude-opus-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"), tt.Text("merged")).
		Write(claudePath); err != nil {
		t.Fatal(err)
	}
	codexPath := tt.CodexPath(dir, tt.At("10:02"), "x")
	if err := tt.NewCodex("x").Meta(tt.At("10:02"), "/w", "T3 Code", "").
		User(tt.At("10:02"), "review").Assistant(tt.At("10:04"), "ok").Write(codexPath); err != nil {
		t.Fatal(err)
	}
	trajectory, _ := transcript.Normalize([]transcript.Source{
		{Session: parse(t, claudePath), Match: model.MatchRootCommit},
		{Session: parse(t, codexPath), Match: model.MatchRootCommit},
	}, transcript.Options{})
	codex := trajectory.Agents[1]
	if codex.Provider != transcript.ProviderCodex || codex.Parent == nil || *codex.Parent != "a1" || codex.ParentLink != model.ParentTime {
		t.Fatalf("codex agent: %+v", codex)
	}
}
