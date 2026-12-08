package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/e2e/fixture"
	"github.com/Barney241/agentmark/e2e/harness"
	"github.com/Barney241/agentmark/internal/discover"
	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	stubAgentEnv       = "STUB_AGENT_MODE"
	stubAgentCostEnv   = "STUB_AGENT_COST_USD"
	stubAgentReport    = "stub-agent.json"
	stubAgentMarker    = "\nfunc stubAgentWasHere() {}\n"
	stubFailingCase    = 1
	codexPendingReason = "Codex quota until Dec 10"
	e2eRunTimeout      = 30 * time.Minute
	liveWorkflow       = ".github/workflows/e2e-live.yml"
	ciWorkflow         = ".github/workflows/ci.yml"
	privateTaskCount   = 3
	hostTrialRoot      = "/var/tmp"
)

var privateStandIns = []string{"login-rate-limit", "orders-table", "slow-reports"}

type trialRunsState struct {
	task        *taskpack.Task
	workRoot    string
	credentials string
	outcomes    []grade.TrialOutcome
	calibration model.Calibration
	output      bytes.Buffer
	runner      *caseRunner
	capUSD      float64
	fixtureDir  string
	live        fixture.Live
	bound       []string
	fixture     *fixture.Fixture
	rootCommit  string
	e2e         harness.Outcome
	judge       *harness.JudgeRig
	private     privatePack
}

type privatePack struct {
	tasks    string
	fixtures []*fixture.Fixture
	judge    *harness.JudgeRig
	outcome  harness.Outcome
}

type stubReport struct {
	Args        []string `json:"args"`
	Cwd         string   `json:"cwd"`
	AgentEnv    []string `json:"agent_env"`
	ConfigDir   string   `json:"config_dir"`
	ConfigFiles []string `json:"config_files"`
	Credentials []string `json:"credentials"`
	Inherited   []string `json:"inherited_instructions"`
	Session     string   `json:"session"`
}

func (w *world) trialRuns() *trialRunsState {
	if w.trialRunsState == nil {
		w.trialRunsState = &trialRunsState{}
	}
	return w.trialRunsState
}

func (w *world) registerTrialRuns(sc *godog.ScenarioContext) {
	sc.Step(`^a prepared blind trial dir for "([^"]*)"$`, w.preparedBlindTrial)
	sc.Step(`^the harness runs "claude -p <TASK\.md text>" with that dir as cwd and CLAUDE_CONFIG_DIR set to a temp dir holding only copied credentials$`, w.harnessRunsClaude)
	sc.Step(`^no user CLAUDE\.md, settings, plugins, hooks or MCP servers are loaded$`, w.noUserConfigLoaded)
	sc.Step(`^the native transcript lands in "<temp>/projects/<slug>/" and is matched by root commit$`, w.nativeTranscriptMatched)
	sc.Step(`^the harness records wall time, the diff and the per-case pass rate$`, w.harnessRecordsRun)
	sc.Step(`^the harness runs "codex exec <TASK\.md text>" in the trial dir with CODEX_HOME set to a temp dir holding only copied credentials$`, codexPending)
	sc.Step(`^the rollout in "<temp>/sessions/…" is matched and parsed$`, codexPending)
	sc.Step(`^a cap of (\d+) USD for a calibration batch$`, w.calibrationCap)
	sc.Step(`^the running total of trial cost reaches the cap$`, w.runningTotalReachesCap)
	sc.Step(`^remaining runs are skipped and reported as skipped$`, w.remainingRunsSkipped)
	sc.Step(`^a trial is saved as a fixture$`, w.trialSavedAsFixture)
	sc.Step(`^transcripts are redacted, the task dir and task token are replaced by "\{\{TASK_DIR\}\}" and "\{\{TASK_TOKEN\}\}", timestamps become offsets from run start, and they are stored with the diff and answers under "e2e/fixtures/<task>/<run>/" in the repo that owns the task \(public for hello-api, agentmark-tasks for real tasks\)$`, w.fixtureIsRedacted)
	sc.Step(`^a SHA-256 manifest is written so CI detects edits$`, w.manifestDetectsEdits)
	sc.Step(`^a recorded fixture participant$`, w.recordedFixtureParticipant)
	sc.Step(`^the e2e harness has run "agentmark start"$`, w.harnessRanStart)
	sc.Step(`^it substitutes the real task dir, the new task token and run\.started_at plus each offset into the fixture transcripts$`, w.fixtureSubstituted)
	sc.Step(`^places them under a temp CLAUDE_CONFIG_DIR or CODEX_HOME, so discovery matches them by root commit within the run window$`, w.boundFixtureDiscovered)
	sc.Step(`^recorded fixtures for "examples/tasks/hello-api" and recorded judge responses$`, w.publicFixturesRecorded)
	sc.Step(`^the public repo's CI runs the e2e suite without network$`, w.publicE2ERuns)
	sc.Step(`^a fixture participant joins, starts, submits via the CLI against a real agentmarkd, and the sandbox grades it$`, w.fixtureParticipantGraded)
	sc.Step(`^the stubbed judge replays recorded responses$`, w.stubbedJudgeReplayed)
	sc.Step(`^the report and leaderboard show the expected score within ±0\.1$`, w.reportAndBoardMatch)
	sc.Step(`^recorded fixtures for 3 real tasks stored in agentmark-tasks$`, w.privateFixtures)
	sc.Step(`^agentmark-tasks CI checks out agentmark at a pinned ref and mounts itself as AGENTMARK_TASKS_DIR$`, w.privatePackMounted)
	sc.Step(`^the same e2e runs over all 3 tasks$`, w.privateE2ECoversAllTasks)
	sc.Step(`^no private fixture or task file is ever committed to the public repo$`, noPrivateFilesCommitted)
	sc.Step(`^ANTHROPIC_API_KEY is available in a manual workflow$`, liveWorkflowHasSecret)
	sc.Step(`^the live e2e runs$`, liveWorkflowRuns)
	sc.Step(`^fresh trials solve the tasks, the real judge grades, and the run reports scores and cost$`, liveWorkflowReports)
	sc.Step(`^the transcript parsers change$`, w.transcriptParsersChange)
	sc.Step(`^every fixture still normalizes to its golden trajectory, or the golden file is updated in the same PR$`, w.fixturesMatchGolden)
}

func codexPending() error {
	return fmt.Errorf("%w: %s", godog.ErrPending, codexPendingReason)
}

func runStubClaude() int {
	if err := stubClaude(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 3
	}
	return 0
}

func stubClaude() error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	configDir := os.Getenv("CLAUDE_CONFIG_DIR")
	report := stubReport{Args: os.Args[1:], Cwd: cwd, ConfigDir: configDir}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "CLAUDE") || strings.HasPrefix(name, "ANTHROPIC") {
			report.AgentEnv = append(report.AgentEnv, name)
		}
	}
	entries, err := os.ReadDir(configDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		report.ConfigFiles = append(report.ConfigFiles, entry.Name())
	}
	var credentials map[string]json.RawMessage
	raw, err := os.ReadFile(filepath.Join(configDir, ".credentials.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &credentials); err != nil {
		return err
	}
	for key := range credentials {
		report.Credentials = append(report.Credentials, key)
	}
	for dir := cwd; ; dir = filepath.Dir(dir) {
		for _, name := range []string{"CLAUDE.md", "AGENTS.md", ".claude"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				report.Inherited = append(report.Inherited, filepath.Join(dir, name))
			}
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	if err := appendFile(filepath.Join(cwd, "server.go"), stubAgentMarker); err != nil {
		return err
	}
	report.Session = filepath.Join(configDir, "projects", fixture.ProjectSlug(cwd), "stub-session.jsonl")
	if err := os.MkdirAll(filepath.Dir(report.Session), 0o700); err != nil {
		return err
	}
	line := fmt.Sprintf(`{"type":"user","sessionId":"stub-session","uuid":"u1","cwd":%q,"timestamp":%q,"message":{"role":"user","content":"solve it"}}`+"\n", cwd, time.Now().UTC().Format(time.RFC3339Nano))
	if err := os.WriteFile(report.Session, []byte(line), 0o600); err != nil {
		return err
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(cwd), stubAgentReport), encoded, 0o600); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	cost := os.Getenv(stubAgentCostEnv)
	if cost == "" {
		cost = "0.05"
	}
	fmt.Println(`{"type":"system","subtype":"init","model":"stub-model"}`)
	fmt.Printf(`{"type":"result","subtype":"success","num_turns":2,"total_cost_usd":%s,"usage":{"input_tokens":10,"output_tokens":20}}`+"\n", cost)
	return nil
}

func appendFile(path, text string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if _, err := file.WriteString(text); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

type caseRunner struct {
	jobs  []string
	cases int
}

func (r *caseRunner) Run(_ context.Context, spec grade.Spec) (grade.Run, error) {
	r.jobs = append(r.jobs, spec.JobID)
	var outputs []taskpack.RunnerOutput
	for _, runner := range spec.Plan.Runners {
		var stdout bytes.Buffer
		r.cases = len(runner.GoTests)
		for i, name := range runner.GoTests {
			action := "pass"
			if i == stubFailingCase {
				action = "fail"
			}
			fmt.Fprintf(&stdout, "{\"Action\":%q,\"Test\":%q}\n", action, name)
		}
		outputs = append(outputs, taskpack.RunnerOutput{Index: runner.Index, Stdout: stdout.Bytes()})
	}
	return grade.Run{Outputs: outputs}, nil
}

func (r *caseRunner) ran(suffix string) bool {
	return slices.ContainsFunc(r.jobs, func(job string) bool { return strings.HasSuffix(job, suffix) })
}

func (w *world) preparedBlindTrial(taskID string) error {
	s := w.trialRuns()
	err := w.withT(func(t *testingT) {
		dir := packtest.CopyExample(t, w.packDir, taskID)
		task, err := taskpack.LoadTask(context.Background(), dir, taskpack.Options{})
		if err != nil {
			t.Fatal(err)
		}
		s.task = task
	})
	if err != nil {
		return err
	}
	workRoot, err := w.safeTrialWorkRoot(s.task.Dir)
	if err != nil {
		return err
	}
	s.workRoot = workRoot
	return w.userClaudeConfig()
}

func (w *world) safeTrialWorkRoot(taskDir string) (string, error) {
	preferred := filepath.Join(w.root, "trials")
	refusal := grade.CheckWorkRoot(preferred, taskDir)
	if refusal == nil {
		return preferred, nil
	}
	fallback, err := os.MkdirTemp(hostTrialRoot, "agentmark-acceptance-trials-")
	if err != nil {
		return "", fmt.Errorf("%w (and no clean fallback under %s: %v)", refusal, hostTrialRoot, err)
	}
	w.cleanups = append(w.cleanups, func() { os.RemoveAll(fallback) })
	if err := grade.CheckWorkRoot(fallback, taskDir); err != nil {
		return "", fmt.Errorf("%w; fallback refused too: %v", refusal, err)
	}
	return fallback, nil
}

func (w *world) userClaudeConfig() error {
	s := w.trialRuns()
	s.credentials = filepath.Join(w.root, "user-home", ".claude")
	files := map[string]string{
		".credentials.json":              fmt.Sprintf(`{"claudeAiOauth":{"accessToken":"stub-access","expiresAt":%d},"mcpOAuth":{"server":"stub"}}`, time.Now().Add(48*time.Hour).UnixMilli()),
		"CLAUDE.md":                      "Always answer in pirate speak.",
		"settings.json":                  `{"hooks":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"false"}]}]},"enabledPlugins":{"stub@market":true}}`,
		"plugins/installed_plugins.json": `{"plugins":{"stub@market":{}}}`,
		".mcp.json":                      `{"mcpServers":{"user-server":{"command":"false"}}}`,
	}
	for rel, content := range files {
		path := filepath.Join(s.credentials, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) useStubAgent(costUSD float64) error {
	for name, value := range map[string]string{stubAgentEnv: grade.HarnessClaude, stubAgentCostEnv: strconv.FormatFloat(costUSD, 'f', 2, 64)} {
		previous, had := os.LookupEnv(name)
		if err := os.Setenv(name, value); err != nil {
			return err
		}
		w.cleanups = append(w.cleanups, func() {
			if had {
				os.Setenv(name, previous)
				return
			}
			os.Unsetenv(name)
		})
	}
	return nil
}

func (w *world) calibrate(agents []grade.AgentSpec, budgetUSD, capUSD float64) error {
	s := w.trialRuns()
	self, err := os.Executable()
	if err != nil {
		return err
	}
	s.runner = &caseRunner{}
	s.output.Reset()
	calibrator := grade.Calibrator{
		Runner:      s.runner,
		Out:         &s.output,
		Agents:      agents,
		Setup:       grade.SetupOneShot,
		BudgetUSD:   budgetUSD,
		CapUSD:      capUSD,
		Timeout:     time.Minute,
		WorkRoot:    s.workRoot,
		Binaries:    map[string]string{grade.HarnessClaude: self},
		Credentials: grade.CredentialSources{ClaudeDir: s.credentials},
		KeepWork:    true,
	}
	calibration, err := calibrator.Calibrate(context.Background(), s.task)
	s.calibration = calibration
	if err != nil {
		return fmt.Errorf("%w\n%s", err, s.output.String())
	}
	return nil
}

func (w *world) harnessRunsClaude() error {
	if err := w.useStubAgent(0.05); err != nil {
		return err
	}
	return w.calibrate([]grade.AgentSpec{{Harness: grade.HarnessClaude, Model: "stub-model"}}, 1, 15)
}

func (w *world) trialRoot(runID string) string {
	s := w.trialRuns()
	return filepath.Join(s.workRoot, s.task.ID(), runID)
}

func (w *world) stubReport(runID string) (stubReport, error) {
	var report stubReport
	raw, err := os.ReadFile(filepath.Join(w.trialRoot(runID), stubAgentReport))
	if err != nil {
		return report, fmt.Errorf("the stub claude never ran: %w\n%s", err, w.trialRuns().output.String())
	}
	return report, json.Unmarshal(raw, &report)
}

func (w *world) noUserConfigLoaded() error {
	report, err := w.stubReport("r1")
	if err != nil {
		return err
	}
	if !strings.HasPrefix(report.ConfigDir, w.trialRoot("r1")) {
		return fmt.Errorf("CLAUDE_CONFIG_DIR %s is not a temp dir of the trial", report.ConfigDir)
	}
	if report.Cwd != filepath.Join(w.trialRoot("r1"), "task") {
		return fmt.Errorf("claude ran in %s", report.Cwd)
	}
	slices.Sort(report.ConfigFiles)
	if !slices.Equal(report.ConfigFiles, []string{".credentials.json", "gitconfig"}) {
		return fmt.Errorf("the temp config dir holds %v, want only the copied credentials", report.ConfigFiles)
	}
	if !slices.Equal(report.Credentials, []string{"claudeAiOauth"}) {
		return fmt.Errorf("copied credentials hold %v, want only the OAuth login", report.Credentials)
	}
	if !slices.Equal(report.AgentEnv, []string{"CLAUDE_CONFIG_DIR"}) {
		return fmt.Errorf("claude saw agent env %v", report.AgentEnv)
	}
	if len(report.Inherited) > 0 {
		return fmt.Errorf("claude could inherit instructions from %v", report.Inherited)
	}
	args := strings.Join(report.Args, " ")
	for _, want := range []string{"-p", "--strict-mcp-config", `--mcp-config {"mcpServers":{}}`, "--disable-slash-commands", "--settings"} {
		if !strings.Contains(args, want) {
			return fmt.Errorf("claude args lack %q: %s", want, args)
		}
	}
	if strings.Contains(args, "hooks") || strings.Contains(args, "Plugins") {
		return fmt.Errorf("claude args carry user hooks or plugins: %s", args)
	}
	return nil
}

func (w *world) nativeTranscriptMatched() error {
	report, err := w.stubReport("r1")
	if err != nil {
		return err
	}
	want := filepath.Join(report.ConfigDir, "projects", fixture.ProjectSlug(report.Cwd)) + string(filepath.Separator)
	if !strings.HasPrefix(report.Session, want) {
		return fmt.Errorf("transcript %s is not under %s", report.Session, want)
	}
	roots := discover.GitRootCommits(context.Background(), report.Cwd)
	if len(roots) != 1 {
		return fmt.Errorf("trial dir has root commits %v", roots)
	}
	start, end := discover.WindowFor(time.Now().Add(-time.Minute), time.Now())
	scanner := &discover.Scanner{Home: filepath.Join(w.root, "nobody"), RepoRoots: discover.GitRootCommits, Getenv: func(key string) string {
		if key == "CLAUDE_CONFIG_DIR" {
			return report.ConfigDir
		}
		return ""
	}}
	matches, err := scanner.Find(context.Background(), discover.Query{RootCommit: roots[0], TaskID: w.trialRuns().task.ID(), TaskDir: report.Cwd, WindowStart: start, WindowEnd: end})
	if err != nil {
		return err
	}
	if len(matches) != 1 || matches[0].Path != report.Session || matches[0].Method != model.MatchRootCommit {
		return fmt.Errorf("discovery matched %+v, want %s by root commit", matches, report.Session)
	}
	return nil
}

func (w *world) harnessRecordsRun() error {
	s := w.trialRuns()
	if len(s.calibration.Runs) != 1 {
		return fmt.Errorf("calibration has %d runs\n%s", len(s.calibration.Runs), s.output.String())
	}
	run := s.calibration.Runs[0]
	if run.WallS <= 0 {
		return fmt.Errorf("wall time %v was not recorded", run.WallS)
	}
	cases := s.runner.cases
	want := math.Round(float64(cases-1)/float64(cases)*100) / 100
	if cases < 2 || run.PassRate != want {
		return fmt.Errorf("pass rate %.2f, want %d of %d cases", run.PassRate, cases-1, cases)
	}
	if !s.runner.ran("-" + run.ID) {
		return fmt.Errorf("the diff of %s was never graded: %v", run.ID, s.runner.jobs)
	}
	trial := grade.TrialDir{Root: w.trialRoot(run.ID), Workdir: filepath.Join(w.trialRoot(run.ID), "task")}
	diff, err := trial.Diff(context.Background())
	if err != nil {
		return err
	}
	if !strings.Contains(string(diff), "stubAgentWasHere") {
		return fmt.Errorf("the recorded diff lacks the agent's change:\n%s", diff)
	}
	return nil
}

func (w *world) calibrationCap(capUSD int) error {
	s := w.trialRuns()
	s.capUSD = float64(capUSD)
	return w.preparedBlindTrial(privateStandIns[0])
}

func (w *world) runningTotalReachesCap() error {
	s := w.trialRuns()
	if err := w.useStubAgent(s.capUSD / 2); err != nil {
		return err
	}
	agents := []grade.AgentSpec{
		{Harness: grade.HarnessClaude, Model: "model-a"},
		{Harness: grade.HarnessClaude, Model: "model-b"},
		{Harness: grade.HarnessClaude, Model: "model-c"},
		{Harness: grade.HarnessClaude, Model: "model-d"},
	}
	return w.calibrate(agents, s.capUSD, s.capUSD)
}

func (w *world) remainingRunsSkipped() error {
	s := w.trialRuns()
	if len(s.calibration.Runs) != 2 {
		return fmt.Errorf("%d runs ran under a $%.0f cap at $%.2f each\n%s", len(s.calibration.Runs), s.capUSD, s.capUSD/2, s.output.String())
	}
	out := s.output.String()
	for _, label := range []string{"claude-model-c", "claude-model-d"} {
		want := fmt.Sprintf("skipped %s: batch cost cap $%.2f reached", label, s.capUSD)
		if !strings.Contains(out, want) {
			return fmt.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(w.trialRoot("r3")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("a skipped run still staged a trial dir: %v", err)
	}
	return nil
}

func (w *world) trialSavedAsFixture() error {
	s := w.trialRuns()
	root := filepath.Join(w.root, "recording")
	s.live = fixture.Live{
		TaskDir:         filepath.Join(root, "work", "agentmark-ABCD-EFGH", "1-hello-api"),
		TaskToken:       "amt_ABCDEFGHIJKLMNOPQRST",
		ServerURL:       "http://127.0.0.1:41234",
		MCPToken:        "amm_0123456789abcdefghij",
		StartedAt:       time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC),
		Home:            filepath.Join(root, "participant"),
		ClaudeConfigDir: filepath.Join(root, "participant", "claude-config"),
	}
	at := func(offset time.Duration) string {
		return s.live.StartedAt.Add(offset).Format("2006-01-02T15:04:05.000Z")
	}
	lines := []string{
		`{"type":"user","sessionId":"s1","uuid":"u1","parentUuid":null,"cwd":"` + s.live.TaskDir + `","timestamp":"` + at(2*time.Second) + `","message":{"role":"user","content":"Task token ` + s.live.TaskToken + `; mail grace.hopper@corp.test"}}`,
		`{"type":"assistant","sessionId":"s1","uuid":"a1","parentUuid":"u1","cwd":"` + s.live.TaskDir + `","timestamp":"` + at(95*time.Second) + `","message":{"id":"m1","role":"assistant","model":"stub-model","content":[{"type":"text","text":"edited ` + s.live.TaskDir + `/server.go"}],"usage":{"input_tokens":10,"output_tokens":5}}}`,
	}
	session := filepath.Join(s.live.ClaudeConfigDir, "projects", fixture.ProjectSlug(s.live.TaskDir), "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(session), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(session, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	s.fixtureDir = filepath.Join(w.root, "task-repo", "e2e", "fixtures", packtest.ExampleTaskID, "r1")
	_, err := fixture.Record(s.fixtureDir, fixture.Recording{
		Live:    s.live,
		Meta:    fixture.Meta{TaskID: packtest.ExampleTaskID, Run: "r1", Agent: "claude-code", Model: "stub-model"},
		Diff:    []byte("diff --git a/server.go b/server.go\n+func greet() {}\n"),
		Answers: [2]string{"Added the endpoint.", "Tests pass."},
	})
	return err
}

func (w *world) fixtureIsRedacted() error {
	s := w.trialRuns()
	raw, err := os.ReadFile(filepath.Join(s.fixtureDir, fixture.TranscriptsDir, fixture.ProviderClaude, "projects", "task", "s1.jsonl"))
	if err != nil {
		return err
	}
	text := string(raw)
	for _, gone := range []string{s.live.TaskDir, s.live.TaskToken, s.live.Home, "grace.hopper@corp.test", "2026-12-07"} {
		if strings.Contains(text, gone) {
			return fmt.Errorf("the fixture transcript still holds %q", gone)
		}
	}
	for _, want := range []string{`"cwd":"{{TASK_DIR}}"`, "{{TASK_TOKEN}}", "{{TASK_DIR}}/server.go", `"timestamp":"1970-01-01T00:00:02.000Z"`, `"timestamp":"1970-01-01T00:01:35.000Z"`} {
		if !strings.Contains(text, want) {
			return fmt.Errorf("the fixture transcript lacks %q:\n%s", want, text)
		}
	}
	fx, err := fixture.Load(s.fixtureDir)
	if err != nil {
		return err
	}
	diff, err := fx.Diff()
	if err != nil || !strings.Contains(string(diff), "func greet()") {
		return fmt.Errorf("diff not stored: %q %v", diff, err)
	}
	answers, err := fx.Answers()
	if err != nil || answers[0] != "Added the endpoint." {
		return fmt.Errorf("answers not stored: %q %v", answers, err)
	}
	if fx.Name() != packtest.ExampleTaskID+"/r1" {
		return fmt.Errorf("fixture is named %s", fx.Name())
	}
	return publicFixturesAreHelloAPIOnly()
}

func publicFixturesAreHelloAPIOnly() error {
	fixtures, err := fixture.Discover(filepath.Join(packtest.RepoRoot(), "e2e", "fixtures"))
	if err != nil {
		return err
	}
	if len(fixtures) == 0 {
		return errors.New("the public repo has no hello-api fixture")
	}
	for _, fx := range fixtures {
		if fx.Meta.TaskID != packtest.ExampleTaskID {
			return fmt.Errorf("the public repo holds a fixture for %s; real task fixtures live in agentmark-tasks", fx.Name())
		}
	}
	return nil
}

func (w *world) manifestDetectsEdits() error {
	dir := w.trialRuns().fixtureDir
	if err := fixture.VerifyManifest(dir); err != nil {
		return err
	}
	manifest, err := os.ReadFile(filepath.Join(dir, fixture.ManifestFile))
	if err != nil {
		return err
	}
	if len(strings.Fields(strings.SplitN(string(manifest), "\n", 2)[0])[0]) != 64 {
		return fmt.Errorf("manifest lines are not SHA-256 digests:\n%s", manifest)
	}
	if err := appendFile(filepath.Join(dir, fixture.DiffFile), "+tampered\n"); err != nil {
		return err
	}
	if err := fixture.VerifyManifest(dir); err == nil || !strings.Contains(err.Error(), fixture.DiffFile) {
		return fmt.Errorf("an edited diff passed the manifest check: %v", err)
	}
	return nil
}

func helloAPIFixture() (*fixture.Fixture, error) {
	fixtures, err := fixture.Discover(filepath.Join(packtest.RepoRoot(), "e2e", "fixtures"))
	if err != nil {
		return nil, err
	}
	for _, fx := range fixture.OnePerTask(fixtures) {
		if fx.Meta.TaskID == packtest.ExampleTaskID {
			return fx, nil
		}
	}
	return nil, errors.New("no hello-api fixture under e2e/fixtures")
}

func (w *world) recordedFixtureParticipant() error {
	fx, err := helloAPIFixture()
	if err != nil {
		return err
	}
	w.trialRuns().fixture = fx
	return fixture.VerifyManifest(fx.Dir)
}

func (w *world) harnessRanStart() error {
	s := w.trialRuns()
	ada := w.person("Ada")
	if err := w.ensureSession(); err != nil {
		return err
	}
	if err := w.started(ada); err != nil {
		return err
	}
	assignment, err := w.assignmentFor(ada, mcpTask)
	if err != nil {
		return err
	}
	run, err := w.activeRun(ada)
	if err != nil {
		return err
	}
	taskDir, err := w.taskDirOf(ada, mcpTask)
	if err != nil {
		return err
	}
	home := filepath.Join(w.root, "fixture-home")
	s.rootCommit = assignment.GetString("root_commit")
	s.live = fixture.Live{
		TaskDir:         taskDir,
		TaskToken:       assignment.GetString("task_token"),
		ServerURL:       w.loop().url,
		StartedAt:       run.GetDateTime("started_at").Time(),
		Home:            home,
		ClaudeConfigDir: filepath.Join(home, "claude-config"),
		CodexHome:       filepath.Join(home, "codex-home"),
	}
	if s.rootCommit == "" || s.live.TaskToken == "" || s.live.StartedAt.IsZero() {
		return fmt.Errorf("start left root commit %q, token %q, started_at %v", s.rootCommit, s.live.TaskToken, s.live.StartedAt)
	}
	s.bound, err = s.fixture.Bind(s.live)
	return err
}

func (w *world) fixtureSubstituted() error {
	s := w.trialRuns()
	first, _, err := s.fixture.Span()
	if err != nil {
		return err
	}
	if len(s.bound) == 0 {
		return errors.New("nothing was bound")
	}
	raw, err := os.ReadFile(s.bound[0])
	if err != nil {
		return err
	}
	text := string(raw)
	for _, gone := range []string{fixture.TaskDirPlaceholder, fixture.TaskTokenPlaceholder, fixture.ClaudeDirPlaceholder, fixture.HomePlaceholder, "1970-01-01T"} {
		if strings.Contains(text, gone) {
			return fmt.Errorf("bound transcript still holds %q", gone)
		}
	}
	if !strings.Contains(text, `"cwd":"`+s.live.TaskDir+`"`) {
		return fmt.Errorf("bound transcript does not run in %s", s.live.TaskDir)
	}
	firstAt := s.live.StartedAt.Add(first).UTC().Format("2006-01-02T15:04:05.000Z")
	if !strings.Contains(text, firstAt) {
		return fmt.Errorf("bound transcript lacks started_at plus the first offset (%s)", firstAt)
	}
	return nil
}

func (w *world) boundFixtureDiscovered() error {
	s := w.trialRuns()
	for _, path := range s.bound {
		if !strings.HasPrefix(path, s.live.ClaudeConfigDir+string(filepath.Separator)) && !strings.HasPrefix(path, s.live.CodexHome+string(filepath.Separator)) {
			return fmt.Errorf("bound file %s is outside the temp agent homes", path)
		}
	}
	_, last, err := s.fixture.Span()
	if err != nil {
		return err
	}
	start, end := discover.WindowFor(s.live.StartedAt, s.live.StartedAt.Add(last+time.Minute))
	scanner := &discover.Scanner{Home: s.live.Home, RepoRoots: discover.GitRootCommits, Getenv: func(key string) string {
		switch key {
		case "CLAUDE_CONFIG_DIR":
			return s.live.ClaudeConfigDir
		case "CODEX_HOME":
			return s.live.CodexHome
		}
		return ""
	}}
	matches, err := scanner.Find(context.Background(), discover.Query{RootCommit: s.rootCommit, TaskID: mcpTask, TaskDir: s.live.TaskDir, WindowStart: start, WindowEnd: end})
	if err != nil {
		return err
	}
	if len(matches) != len(s.bound) {
		return fmt.Errorf("discovery matched %d of %d bound transcripts", len(matches), len(s.bound))
	}
	for _, match := range matches {
		if match.Method != model.MatchRootCommit {
			return fmt.Errorf("%s matched by %s, not root commit", match.Path, match.Method)
		}
	}
	return nil
}

func hasJudgeResponses(fx *fixture.Fixture) bool {
	entries, err := os.ReadDir(fx.JudgeDir())
	return err == nil && len(entries) > 0
}

func (w *world) publicFixturesRecorded() error {
	fx, err := helloAPIFixture()
	if err != nil {
		return err
	}
	if err := fixture.VerifyManifest(fx.Dir); err != nil {
		return err
	}
	if !fx.HasExpected() {
		return fmt.Errorf("%s has no expected scores", fx.Name())
	}
	if !hasJudgeResponses(fx) {
		return fmt.Errorf("%s has no recorded judge responses under %s", fx.Name(), fixture.JudgeDir)
	}
	w.trialRuns().fixture = fx
	return nil
}

func (w *world) publicE2ERuns() error {
	if err := workflowHas(ciWorkflow, `AGENTMARK_E2E: "1"`, "TestEndToEnd"); err != nil {
		return err
	}
	if os.Getenv(dockerEnv) != "1" {
		return fmt.Errorf("%w: set %s=1 to run the e2e suite against the grading sandbox", godog.ErrPending, dockerEnv)
	}
	s := w.trialRuns()
	ctx, cancel := context.WithTimeout(context.Background(), e2eRunTimeout)
	defer cancel()
	cfg, cleanup, err := harness.Prepare(ctx, packtest.RepoRoot(), packtest.ExamplesDir(), false)
	if err != nil {
		return err
	}
	w.cleanups = append(w.cleanups, cleanup)
	fixtures := []*fixture.Fixture{s.fixture}
	s.judge, err = harness.StartJudge(harness.JudgeReplay, cfg.TasksDir, fixtures, "")
	if err != nil {
		return err
	}
	w.cleanups = append(w.cleanups, s.judge.Close)
	var log bytes.Buffer
	cfg.ServerEnv, cfg.Log = s.judge.Env, &log
	s.e2e, err = harness.Run(ctx, cfg, &harness.Replay{Fixtures: fixtures})
	if err != nil {
		return fmt.Errorf("%w\n%s", err, tail(log.String(), 40))
	}
	return nil
}

func tail(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func (w *world) fixtureParticipantGraded() error {
	s := w.trialRuns()
	if len(s.e2e.Tasks) != 1 || s.e2e.Tasks[0].TaskID != packtest.ExampleTaskID {
		return fmt.Errorf("graded tasks %+v", s.e2e.Tasks)
	}
	tests := s.e2e.Tasks[0].Expected.Tests
	if tests.Total == 0 {
		return errors.New("the sandbox ran no hidden tests")
	}
	return nil
}

func (w *world) stubbedJudgeReplayed() error {
	s := w.trialRuns()
	for _, entry := range s.judge.Env {
		if value, ok := strings.CutPrefix(entry, "AGENTMARK_JUDGE_BASE_URL="); ok && !strings.HasPrefix(value, "http://127.0.0.1:") {
			return fmt.Errorf("the judge talks to %s, not the local replay", value)
		}
	}
	return s.judge.Report()
}

func (w *world) reportAndBoardMatch() error {
	s := w.trialRuns()
	want, err := s.fixture.Expected()
	if err != nil {
		return err
	}
	if err := harness.CompareExpected(want, s.e2e.Tasks[0].Expected, 0.1); err != nil {
		return err
	}
	if diff := s.e2e.Board.Total - want.Total; diff > 0.1 || diff < -0.1 {
		return fmt.Errorf("leaderboard total %.2f, want %.2f", s.e2e.Board.Total, want.Total)
	}
	return nil
}

func (w *world) privateFixtures() error {
	s := w.trialRuns()
	fx, err := helloAPIFixture()
	if err != nil {
		return err
	}
	s.private.tasks = filepath.Join(w.root, "agentmark-tasks")
	fixturesRoot := filepath.Join(s.private.tasks, "e2e", "fixtures")
	err = w.withT(func(t *testingT) {
		for _, id := range privateStandIns {
			packtest.CopyExample(t, s.private.tasks, id)
			packtest.Replace(t, filepath.Join(s.private.tasks, id), "brief.md", "# HELLO-1", "# "+id)
			dir := filepath.Join(fixturesRoot, id, fx.Meta.Run)
			packtest.CopyTree(t, fx.Dir, dir)
			packtest.Replace(t, dir, fixture.MetaFile, `"task_id": "`+packtest.ExampleTaskID+`"`, `"task_id": "`+id+`"`)
			if err := fixture.WriteManifest(dir); err != nil {
				t.Fatal(err)
			}
		}
	})
	if err != nil {
		return err
	}
	s.private.fixtures, err = fixture.Discover(fixturesRoot)
	if err != nil {
		return err
	}
	if len(fixture.OnePerTask(s.private.fixtures)) != privateTaskCount {
		return fmt.Errorf("found %d private fixtures", len(s.private.fixtures))
	}
	return nil
}

func (w *world) privatePackMounted() error {
	if os.Getenv(dockerEnv) != "1" {
		return fmt.Errorf("%w: set %s=1 to run the private-pack e2e against the grading sandbox", godog.ErrPending, dockerEnv)
	}
	s := w.trialRuns()
	ctx, cancel := context.WithTimeout(context.Background(), e2eRunTimeout)
	defer cancel()
	cfg, cleanup, err := harness.Prepare(ctx, packtest.RepoRoot(), s.private.tasks, false)
	if err != nil {
		return err
	}
	w.cleanups = append(w.cleanups, cleanup)
	solver := &harness.Replay{Fixtures: fixture.OnePerTask(s.private.fixtures)}
	s.private.judge, err = harness.StartJudge(harness.JudgeReplay, cfg.TasksDir, solver.Fixtures, "")
	if err != nil {
		return err
	}
	w.cleanups = append(w.cleanups, s.private.judge.Close)
	var log bytes.Buffer
	cfg.ServerEnv, cfg.Log = s.private.judge.Env, &log
	s.private.outcome, err = harness.Run(ctx, cfg, solver)
	if err != nil {
		return fmt.Errorf("%w\n%s", err, tail(log.String(), 40))
	}
	return nil
}

func (w *world) privateE2ECoversAllTasks() error {
	s := w.trialRuns()
	var graded []string
	for _, task := range s.private.outcome.Tasks {
		graded = append(graded, task.TaskID)
	}
	slices.Sort(graded)
	if !slices.Equal(graded, privateStandIns) {
		return fmt.Errorf("the e2e graded %v, want %v", graded, privateStandIns)
	}
	return s.private.judge.Report()
}

func noPrivateFilesCommitted() error {
	if err := publicFixturesAreHelloAPIOnly(); err != nil {
		return err
	}
	tasks, err := packtest.TaskFolders(packtest.RepoRoot())
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if filepath.Base(task) != packtest.ExampleTaskID {
			return fmt.Errorf("the public repo holds task folder %s", task)
		}
	}
	ignore, err := os.ReadFile(filepath.Join(packtest.RepoRoot(), ".gitignore"))
	if err != nil {
		return err
	}
	if !strings.Contains(string(ignore), "agentmark-tasks") {
		return errors.New(".gitignore does not keep the agentmark-tasks clone out")
	}
	return nil
}

func readWorkflow(rel string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(packtest.RepoRoot(), filepath.FromSlash(rel)))
	return string(raw), err
}

func workflowHas(rel string, wants ...string) error {
	text, err := readWorkflow(rel)
	if err != nil {
		return err
	}
	for _, want := range wants {
		if !strings.Contains(text, want) {
			return fmt.Errorf("%s lacks %q", rel, want)
		}
	}
	return nil
}

func liveWorkflowHasSecret() error {
	return workflowHas(liveWorkflow, "workflow_dispatch:", "secrets.ANTHROPIC_API_KEY")
}

func liveWorkflowRuns() error {
	if err := workflowHas(liveWorkflow, "go run ./e2e/cmd/e2e record", "go run ./e2e/cmd/e2e run", "-judge real"); err != nil {
		return err
	}
	return inputsOnlyReachShellThroughEnv(liveWorkflow)
}

var (
	envFromInput  = regexp.MustCompile(`^\s+[A-Z_]+: \$\{\{ inputs\.[a-z_]+ \}\}$`)
	inputInterpol = regexp.MustCompile(`\$\{\{[^}]*\binputs\b`)
)

func inputsOnlyReachShellThroughEnv(rel string) error {
	text, err := readWorkflow(rel)
	if err != nil {
		return err
	}
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\n")
		if inputInterpol.MatchString(line) && !envFromInput.MatchString(line) {
			return fmt.Errorf("%s interpolates an input outside env: %s", rel, strings.TrimSpace(line))
		}
	}
	return nil
}

func liveWorkflowReports() error {
	return workflowHas(liveWorkflow, "shell: bash", "| tee", "== e2e result ==", "GITHUB_STEP_SUMMARY")
}

func (w *world) transcriptParsersChange() error {
	fixtures, err := fixture.Discover(filepath.Join(packtest.RepoRoot(), "e2e", "fixtures"))
	if err != nil {
		return err
	}
	if len(fixtures) == 0 {
		return errors.New("no fixtures to check")
	}
	w.trialRuns().private.fixtures = fixtures
	return nil
}

func (w *world) fixturesMatchGolden() error {
	s := w.trialRuns()
	for _, fx := range s.private.fixtures {
		if err := fx.CheckGolden(); err != nil {
			return err
		}
	}
	drifted := filepath.Join(w.root, "drifted")
	err := w.withT(func(t *testingT) { packtest.CopyTree(t, s.private.fixtures[0].Dir, drifted) })
	if err != nil {
		return err
	}
	golden := filepath.Join(drifted, fixture.GoldenFile)
	raw, err := os.ReadFile(golden)
	if err != nil {
		return err
	}
	stale := bytes.Replace(raw, []byte(`"parser_version": "`), []byte(`"parser_version": "stale-`), 1)
	if bytes.Equal(stale, raw) {
		return errors.New("golden file has no parser_version to age")
	}
	if err := os.WriteFile(golden, stale, 0o644); err != nil {
		return err
	}
	fx, err := fixture.Load(drifted)
	if err != nil {
		return err
	}
	if err := fx.CheckGolden(); err == nil || !strings.Contains(err.Error(), "golden -update") {
		return fmt.Errorf("a drifted golden file was not reported with the update command: %v", err)
	}
	return nil
}
