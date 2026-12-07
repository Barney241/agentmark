package transcript_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/redact"
	"github.com/Barney241/agentmark/internal/transcript"
	tt "github.com/Barney241/agentmark/internal/transcripttest"
)

func escapeHeavyText(size int) string {
	var text strings.Builder
	for text.Len() < size {
		text.WriteString("\t\"<tag>\" & \\path\\ \x01 é\n")
	}
	return text.String()
}

func TestTruncateInputFitsAfterEscaping(t *testing.T) {
	edits := make([]any, 40)
	for i := range edits {
		edits[i] = map[string]any{"old_string": escapeHeavyText(300), "new_string": escapeHeavyText(300)}
	}
	inputs := map[string]any{
		"string":     escapeHeavyText(20 << 10),
		"apply":      map[string]any{"input": escapeHeavyText(20 << 10)},
		"multi edit": map[string]any{"file_path": "/w/a.go", "edits": edits},
		"many keys":  manySmallLeaves(),
	}
	for name, input := range inputs {
		out, err := transcript.TruncateInput(input, transcript.MaxToolInputBytes)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(out) > transcript.MaxToolInputBytes {
			t.Errorf("%s: %d bytes", name, len(out))
		}
		if !json.Valid(out) || !bytes.Contains(out, []byte("truncated")) {
			t.Errorf("%s: bad output %.120s", name, out)
		}
	}
}

func manySmallLeaves() map[string]any {
	leaves := map[string]any{}
	for i := range 400 {
		leaves[fmt.Sprintf("key%03d", i)] = strings.Repeat("v", 40)
	}
	return leaves
}

func TestOversizedToolInputsSurviveEncodeAndValidate(t *testing.T) {
	edits := make([]any, 40)
	for i := range edits {
		edits[i] = map[string]any{"old_string": escapeHeavyText(200), "new_string": escapeHeavyText(200)}
	}
	path := t.TempDir() + "/s.jsonl"
	if err := tt.NewClaude("s", "/w").
		User(tt.At("10:00"), "go").
		Assistant(tt.At("10:01"), "m1", "claude-sonnet-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"),
			tt.ToolUse("t1", "apply_patch", escapeHeavyText(30<<10)),
			tt.ToolUse("t2", "MultiEdit", map[string]any{"file_path": "/w/a.go", "edits": edits})).
		Write(path); err != nil {
		t.Fatal(err)
	}
	trajectory, _ := transcript.Normalize([]transcript.Source{{Session: parse(t, path), Match: model.MatchRootCommit}}, transcript.Options{TaskID: "t"})
	if err := transcript.Validate(trajectory); err != nil {
		t.Fatal(err)
	}
	encoded, err := transcript.Encode(trajectory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := transcript.Read(bytes.NewReader(encoded)); err != nil {
		t.Fatal(err)
	}
}

func TestRedactTrajectoryKeepsLimits(t *testing.T) {
	secret := "SUPERSECRETVALUE123"
	content := strings.Repeat("<"+secret+">", 4000/(len(secret)+2))
	trajectory := &model.Trajectory{
		Version: 1,
		Agents:  []model.Agent{{ID: "a1", Provider: "claude", Kind: model.AgentMain}},
		Events: []model.Event{
			{Seq: 1, Agent: "a1", Kind: model.EventToolCall, Input: mustJSON(t, map[string]any{"content": content})},
			{Seq: 2, Agent: "a1", Kind: model.EventToolResult, Text: strings.Repeat(secret+" ", 4000/(len(secret)+1))},
		},
	}
	redactor, err := redact.New(redact.Options{Env: []string{"MY_TOKEN=" + secret}})
	if err != nil {
		t.Fatal(err)
	}
	if err := transcript.RedactTrajectory(redactor, trajectory); err != nil {
		t.Fatal(err)
	}
	for _, event := range trajectory.Events {
		if len(event.Input) > transcript.MaxToolInputBytes || len(event.Text) > transcript.MaxToolResultBytes+64 {
			t.Fatalf("event %d over limit: input %d text %d", event.Seq, len(event.Input), len(event.Text))
		}
		if strings.Contains(event.Text, secret) || bytes.Contains(event.Input, []byte(secret)) {
			t.Fatalf("event %d kept the secret", event.Seq)
		}
	}
}

func mustJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
