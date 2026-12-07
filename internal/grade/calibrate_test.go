package grade_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/taskpack"
)

const fakeAgentEnv = "FAKE_AGENT_MODE"

func TestMain(m *testing.M) {
	if os.Getenv(fakeAgentEnv) == grade.HarnessClaude {
		os.Exit(fakeClaude())
	}
	os.Exit(m.Run())
}

func fakeClaude() int {
	workdir, _ := os.Getwd()
	server := filepath.Join(workdir, "server.go")
	raw, err := os.ReadFile(server)
	if err != nil {
		return 3
	}
	if err := os.WriteFile(server, append(raw, []byte("\nfunc calibrated() {}\n")...), 0o644); err != nil {
		return 3
	}
	session := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", strings.NewReplacer("/", "-", ".", "-").Replace(workdir), "session-1.jsonl")
	if err := os.MkdirAll(filepath.Dir(session), 0o700); err != nil {
		return 3
	}
	line := fmt.Sprintf(`{"type":"user","cwd":%q,"timestamp":%q,"userID":"0123456789abcdef","note":"reach me at someone@example.com"}`+"\n", workdir, time.Now().UTC().Add(90*time.Second).Format(time.RFC3339Nano))
	if err := os.WriteFile(session, []byte(line), 0o600); err != nil {
		return 3
	}
	fmt.Println(`{"type":"system","subtype":"init","model":"fake-model"}`)
	fmt.Println(`{"type":"result","subtype":"success","num_turns":3,"total_cost_usd":0.42,"usage":{"input_tokens":10,"output_tokens":20,"cache_read_input_tokens":30,"cache_creation_input_tokens":40}}`)
	return 0
}

func calibrationTask(t *testing.T) *taskpack.Task {
	t.Helper()
	pack := t.TempDir()
	dir := packtest.CopyExample(t, pack, packtest.ExampleTaskID)
	task, err := taskpack.LoadTask(context.Background(), dir, taskpack.Options{})
	if err != nil || !task.Valid() {
		t.Fatalf("load: %v %v", err, task.Problems)
	}
	return task
}

func TestBlindTrialContainsOnlyParticipantMaterials(t *testing.T) {
	task := calibrationTask(t)
	trial, err := grade.StageTrial(context.Background(), task, t.TempDir(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	_ = filepath.WalkDir(trial.Workdir, func(path string, entry fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(trial.Workdir, path)
		if entry.IsDir() && rel == ".git" {
			return filepath.SkipDir
		}
		if !entry.IsDir() {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	for _, file := range files {
		for _, secret := range []string{"hidden", "solution.patch", "optimal.md", "rubric.md", "trials", "task.toml"} {
			if strings.HasPrefix(file, secret) {
				t.Errorf("blind dir leaks %s", file)
			}
		}
	}
	joined := strings.Join(files, ",")
	for _, want := range []string{grade.TrialTaskFile, grade.TrialMocksDir + "/tracker.json", "server.go", "go.mod"} {
		if !strings.Contains(joined, want) {
			t.Errorf("blind dir lacks %s: %s", want, joined)
		}
	}
	brief, _ := os.ReadFile(filepath.Join(trial.Workdir, grade.TrialTaskFile))
	if !strings.HasPrefix(string(brief), strings.TrimRight(task.Brief, "\n")) || !strings.Contains(string(brief), "tracker.json") {
		t.Fatalf("TASK.md: %s", brief)
	}
	root, err := trial.RootCommit(context.Background())
	if err != nil || len(root) != 40 {
		t.Fatalf("root commit %q %v", root, err)
	}
	diff, err := trial.Diff(context.Background())
	if err != nil || len(diff) != 0 {
		t.Fatalf("fresh trial has a diff: %q %v", diff, err)
	}
}

func TestWorkRootMustNotInheritAgentInstructions(t *testing.T) {
	if err := grade.CheckWorkRoot(filepath.Join(packtest.RepoRoot(), "tmp-trials"), filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID)); err == nil {
		t.Fatal("work root inside the pack checkout was accepted")
	}
	parent := t.TempDir()
	if err := os.WriteFile(filepath.Join(parent, "CLAUDE.md"), []byte("be sloppy"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := grade.CheckWorkRoot("/dev/shm/agentmark-trials", t.TempDir()); err == nil || !strings.Contains(err.Error(), "private /dev/shm") {
		t.Fatalf("a work root under /dev/shm must be refused: %v", err)
	}
	if err := grade.CheckWorkRoot(filepath.Join(parent, "trials"), t.TempDir()); err == nil || !strings.Contains(err.Error(), "CLAUDE.md") {
		t.Fatalf("work root under a CLAUDE.md was accepted: %v", err)
	}
}

func TestCalibrationBatchWritesTheCanonicalRecord(t *testing.T) {
	task := calibrationTask(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	credentials := t.TempDir()
	oauth := fmt.Sprintf(`{"claudeAiOauth":{"accessToken":"sk-ant-oat01-abcdefghijklmnop","expiresAt":%d},"other":{"secret":"x"}}`, time.Now().Add(24*time.Hour).UnixMilli())
	if err := os.WriteFile(filepath.Join(credentials, ".credentials.json"), []byte(oauth), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeAgentEnv, grade.HarnessClaude)
	var out bytes.Buffer
	calibrator := grade.Calibrator{
		Runner:      &passingRunner{},
		Out:         &out,
		Agents:      []grade.AgentSpec{{Harness: "claude", Model: "model-a"}, {Harness: "claude", Model: "model-b"}, {Harness: "claude", Model: "model-c"}, {Harness: "codex"}},
		Setup:       grade.SetupOneShot,
		BudgetUSD:   1,
		CapUSD:      0.8,
		Timeout:     time.Minute,
		WorkRoot:    t.TempDir(),
		Binaries:    map[string]string{grade.HarnessClaude: self, grade.HarnessCodex: "codex-not-installed-here"},
		Credentials: grade.CredentialSources{ClaudeDir: credentials},
		Now:         func() time.Time { return time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC) },
	}
	calibration, err := calibrator.Calibrate(context.Background(), task)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if len(calibration.Runs) != 2 || !strings.Contains(out.String(), "skipped claude-model-c: batch cost cap $0.80 reached") || !strings.Contains(out.String(), "skipped codex: codex is not installed") {
		t.Fatalf("runs %d, output:\n%s", len(calibration.Runs), out.String())
	}
	raw, err := os.ReadFile(filepath.Join(task.Dir, filepath.FromSlash(taskpack.CalibrationFile)))
	if err != nil {
		t.Fatal(err)
	}
	var written model.Calibration
	if err := json.Unmarshal(raw, &written); err != nil {
		t.Fatal(err)
	}
	run := written.Runs[0]
	if written.TaskID != task.ID() || written.ContentHash != task.ContentHash || written.CalibratedAt.IsZero() || written.Tier != task.Definition.Tier {
		t.Fatalf("header %+v", written)
	}
	if run.ID != "r1" || run.Agent != "claude-code" || run.Model != "model-a" || run.Setup != grade.SetupOneShot || run.PassRate != 1 || run.Turns != 3 || run.CostUSD != 0.42 || run.Tokens.CacheWrite != 40 || run.Transcript != "trials/r1/" {
		t.Fatalf("run %+v", run)
	}
	if written.Verdict.Status != taskpack.VerdictMismatch || written.Verdict.Reason != "need ≥ 4 runs from ≥ 2 models" {
		t.Fatalf("verdict %+v", written.Verdict)
	}
	if written.Medians.CostUSD != 0.42 || written.Medians.OneShotPassRate != 1 {
		t.Fatalf("medians %+v", written.Medians)
	}
	transcripts, _ := filepath.Glob(filepath.Join(task.Dir, "trials", "r1", "*", "*.jsonl"))
	if len(transcripts) != 1 {
		t.Fatalf("transcripts %v", transcripts)
	}
	transcript, _ := os.ReadFile(transcripts[0])
	text := string(transcript)
	if !strings.Contains(text, grade.TaskDirPlaceholder) || !strings.Contains(text, "1970-01-01T00:01:") || strings.Contains(text, "someone@example.com") || strings.Contains(text, "0123456789abcdef") {
		t.Fatalf("transcript not redacted: %s", text)
	}
	if current, err := user.Current(); err == nil && len(current.Username) > 2 && strings.Contains(text, current.Username) {
		t.Fatalf("transcript leaks the username: %s", text)
	}
	reloaded, err := taskpack.LoadTask(context.Background(), task.Dir, taskpack.Options{})
	if err != nil || reloaded.ContentHash != task.ContentHash || reloaded.Calibration == nil {
		t.Fatalf("content hash must ignore trials/: %v", err)
	}
}

type passingRunner struct{}

func (passingRunner) Run(_ context.Context, spec grade.Spec) (grade.Run, error) {
	var outputs []taskpack.RunnerOutput
	for _, runner := range spec.Plan.Runners {
		var stdout bytes.Buffer
		for _, name := range runner.GoTests {
			fmt.Fprintf(&stdout, "{\"Action\":\"pass\",\"Test\":%q}\n", name)
		}
		outputs = append(outputs, taskpack.RunnerOutput{Index: runner.Index, Stdout: stdout.Bytes()})
	}
	return grade.Run{Outputs: outputs}, nil
}

func TestCalibrationCredentialsKeepOnlyTheOAuthLogin(t *testing.T) {
	source := t.TempDir()
	soon := fmt.Sprintf(`{"claudeAiOauth":{"expiresAt":%d}}`, time.Now().Add(time.Minute).UnixMilli())
	if err := os.WriteFile(filepath.Join(source, ".credentials.json"), []byte(soon), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := grade.PrepareAgentHome(grade.HarnessClaude, t.TempDir(), grade.CredentialSources{ClaudeDir: source}, time.Hour); err == nil {
		t.Fatal("a token expiring mid-trial was accepted")
	}
	later := fmt.Sprintf(`{"claudeAiOauth":{"expiresAt":%d},"mcpOAuth":{"x":"y"}}`, time.Now().Add(48*time.Hour).UnixMilli())
	if err := os.WriteFile(filepath.Join(source, ".credentials.json"), []byte(later), 0o600); err != nil {
		t.Fatal(err)
	}
	home, err := grade.PrepareAgentHome(grade.HarnessClaude, t.TempDir(), grade.CredentialSources{ClaudeDir: source}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	copied, _ := os.ReadFile(filepath.Join(home.Dir, ".credentials.json"))
	if strings.Contains(string(copied), "mcpOAuth") {
		t.Fatalf("copied more than the OAuth login: %s", copied)
	}
	env := strings.Join(home.Env(), "\n")
	if !strings.Contains(env, "CLAUDE_CONFIG_DIR="+home.Dir) || strings.Contains(env, "ANTHROPIC_API_KEY=") {
		t.Fatalf("env %s", env)
	}
}
