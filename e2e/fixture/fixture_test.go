package fixture_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Barney241/agentmark/e2e/fixture"
)

const sessionID = "0f0e0d0c-0b0a-4000-8000-000000000001"

func liveTranscript(taskDir, token, server, mcpToken, configDir string, started time.Time) string {
	at := func(offset time.Duration) string { return started.Add(offset).UTC().Format("2006-01-02T15:04:05.000Z") }
	return strings.Join([]string{
		`{"type":"user","sessionId":"` + sessionID + `","uuid":"u1","parentUuid":null,"cwd":"` + taskDir + `","timestamp":"` + at(2*time.Second) + `","message":{"role":"user","content":"Task token: ` + token + ` MCP ` + server + `/mcp Bearer ` + mcpToken + ` config ` + configDir + `"}}`,
		`{"type":"assistant","sessionId":"` + sessionID + `","uuid":"a1","parentUuid":"u1","cwd":"` + taskDir + `","timestamp":"` + at(90*time.Second) + `","message":{"id":"m1","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"tool_use","id":"t1","name":"mcp__agentmark__tracker_get_ticket","input":{"id":"HELLO-1"}}],"usage":{"input_tokens":10,"output_tokens":5}}}`,
	}, "\n") + "\n"
}

func recordFixture(t *testing.T) (string, fixture.Live) {
	t.Helper()
	root := t.TempDir()
	live := fixture.Live{
		TaskDir:         filepath.Join(root, "work", "agentmark-ABCD-EFGH", "1-hello-api"),
		TaskToken:       "amt_ABCDEFGHIJKLMNOPQRST",
		ServerURL:       "http://127.0.0.1:41234",
		MCPToken:        "amm_0123456789abcdefghij",
		StartedAt:       time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC),
		Home:            filepath.Join(root, "participant"),
		ClaudeConfigDir: filepath.Join(root, "participant", "claude-config"),
	}
	session := filepath.Join(live.ClaudeConfigDir, "projects", fixture.ProjectSlug(live.TaskDir), sessionID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(session), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := liveTranscript(live.TaskDir, live.TaskToken, live.ServerURL, live.MCPToken, live.ClaudeConfigDir, live.StartedAt)
	if err := os.WriteFile(session, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "fixtures", "hello-api", "r1")
	_, err := fixture.Record(dir, fixture.Recording{
		Live: live, Diff: []byte("diff --git a/x.go b/x.go\n+// 2026-12-07T09:00:00Z stays\n"), Answers: [2]string{"one", "two"},
		Meta:     fixture.Meta{TaskID: "hello-api", Run: "r1", Agent: "claude-code"},
		Expected: &fixture.Expected{Total: 50, Scores: map[string]float64{"correctness": 45}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir, live
}

func TestRecordReplacesLiveValuesWithPlaceholdersAndOffsets(t *testing.T) {
	dir, live := recordFixture(t)
	raw, err := os.ReadFile(filepath.Join(dir, fixture.TranscriptsDir, "claude", "projects", "task", sessionID+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, gone := range []string{live.TaskDir, live.TaskToken, live.ServerURL, live.MCPToken, live.Home, "2026-12-07T09:"} {
		if strings.Contains(text, gone) {
			t.Errorf("recorded transcript still holds %q", gone)
		}
	}
	for _, want := range []string{`"cwd":"{{TASK_DIR}}"`, "{{TASK_TOKEN}}", "{{SERVER_URL}}/mcp", "{{MCP_TOKEN}}", "{{CLAUDE_CONFIG_DIR}}", `"timestamp":"1970-01-01T00:00:02.000Z"`, `"timestamp":"1970-01-01T00:01:30.000Z"`} {
		if !strings.Contains(text, want) {
			t.Errorf("recorded transcript lacks %q", want)
		}
	}
	diff, _ := os.ReadFile(filepath.Join(dir, fixture.DiffFile))
	if !strings.Contains(string(diff), "2026-12-07T09:00:00Z stays") {
		t.Errorf("diff timestamps must stay absolute, got %s", diff)
	}
	if err := fixture.VerifyManifest(dir); err != nil {
		t.Fatal(err)
	}
	fx, err := fixture.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.CheckGolden(); err != nil {
		t.Fatal(err)
	}
}

func TestBindSubstitutesTheLiveRunAndPlacesTranscripts(t *testing.T) {
	dir, recorded := recordFixture(t)
	fx, err := fixture.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	live := fixture.Live{
		TaskDir: filepath.Join(root, "agentmark-WXYZ-0123", "1-hello-api"), TaskToken: "amt_ZYXWVUTSRQPONMLKJIHG", ServerURL: "http://127.0.0.1:9",
		MCPToken: "amm_live", StartedAt: time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC), Home: filepath.Join(root, "home"), ClaudeConfigDir: filepath.Join(root, "home", "cfg"),
	}
	before := time.Now().Add(-time.Second)
	placed, err := fx.Bind(live)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(live.ClaudeConfigDir, "projects", fixture.ProjectSlug(live.TaskDir), sessionID+".jsonl")
	if len(placed) != 1 || placed[0] != want {
		t.Fatalf("placed %v, want [%s]", placed, want)
	}
	info, err := os.Stat(want)
	if err != nil || info.ModTime().Before(before) {
		t.Fatalf("placed file mtime %v must be fresh so discovery sees it (err %v)", info.ModTime(), err)
	}
	raw, _ := os.ReadFile(want)
	bound := string(raw)
	expected := liveTranscript(live.TaskDir, live.TaskToken, live.ServerURL, live.MCPToken, live.ClaudeConfigDir, live.StartedAt)
	if bound != expected {
		t.Fatalf("bound transcript differs from a live one\n got: %s\nwant: %s", bound, expected)
	}
	if strings.Contains(bound, recorded.TaskDir) {
		t.Fatal("bound transcript leaks the recording run")
	}
	calls, err := fx.MCPCalls()
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].Tool != "tracker_get_ticket" || string(calls[0].Arguments) != `{"id":"HELLO-1"}` {
		t.Fatalf("mcp calls %+v", calls)
	}
}

func TestManifestDetectsEditedAddedAndMissingFiles(t *testing.T) {
	dir, _ := recordFixture(t)
	answers := filepath.Join(dir, fixture.AnswersFile)
	if err := os.WriteFile(answers, []byte(`["edited","x"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, fixture.DiffFile)); err != nil {
		t.Fatal(err)
	}
	err := fixture.VerifyManifest(dir)
	if err == nil {
		t.Fatal("manifest accepted edited files")
	}
	for _, want := range []string{"answers.json was edited", "extra.txt is not in the manifest", "diff.patch is listed but missing"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("manifest error %q lacks %q", err, want)
		}
	}
}

func TestGoldenFailsOnParserDrift(t *testing.T) {
	dir, _ := recordFixture(t)
	golden := filepath.Join(dir, fixture.GoldenFile)
	raw, _ := os.ReadFile(golden)
	if err := os.WriteFile(golden, []byte(strings.Replace(string(raw), `"output": 5`, `"output": 6`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	fx, _ := fixture.Load(dir)
	if err := fx.CheckGolden(); err == nil || !strings.Contains(err.Error(), "golden") {
		t.Fatalf("golden drift not detected: %v", err)
	}
}

func TestScanPersonalFlagsIdentityKeysAndHomes(t *testing.T) {
	dir := t.TempDir()
	id := fixture.Identity{Home: "/home/ada", Username: "ada", Names: []string{"Ada Lovelace"}, Emails: []string{"ada@lovelace.dev"}}
	clean := `{"cwd":"{{TASK_DIR}}","author":"agentmark <tasks@agentmark.invalid>","x":"/tmp/participant/home/cfg"}`
	if err := os.WriteFile(filepath.Join(dir, "clean.jsonl"), []byte(clean), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fixture.ScanPersonal(dir, id); err != nil {
		t.Fatalf("clean fixture flagged: %v", err)
	}
	for name, text := range map[string]string{
		"home":  `"cwd":"/home/ada/src"`,
		"key":   `ANTHROPIC_API_KEY=sk-ant-api03-abcdefghijklmnopqrstuvwxyz`,
		"email": `mail ada@lovelace.dev`,
		"name":  `Git user: Ada Lovelace`,
		"user":  `whoami: ada`,
		"token": `amd_ABCDEFGHIJKLMNOPQRSTUV`,
	} {
		sub := filepath.Join(dir, name)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, "leak.jsonl"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := fixture.ScanPersonal(sub, id); err == nil {
			t.Errorf("%s leak not flagged: %s", name, text)
		}
	}
}
