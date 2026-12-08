package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/discover"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/redact"
	"github.com/Barney241/agentmark/internal/transcript"
	tt "github.com/Barney241/agentmark/internal/transcripttest"
)

const (
	taskUnderTest   = "login-rate-limit"
	secondTask      = "orders-table"
	secondTaskToken = "amt_Orders9"
	claudeSlug      = "-agentmark-login-rate-limit"
)

type transcriptWorld struct {
	home        string
	sessionDir  string
	repo        string
	rootCommit  string
	token       string
	startedAt   time.Time
	env         map[string]string
	extraRoots  []string
	otherTasks  []discover.TaskRef
	files       map[string]string
	current     string
	pending     []func() error
	matches     []discover.Match
	discovered  bool
	trajectory  *model.Trajectory
	report      transcript.Report
	payload     string
	cliEnv      []string
	redactHome  string
	redactUser  string
	redactExtra []string
	keep        []string
	secret      string
	evidence    []string
	content     string
	lastClaude  *tt.Claude
}

func (w *world) transcripts() *transcriptWorld {
	if w.traj == nil {
		w.traj = &transcriptWorld{
			home:       filepath.Join(w.root, "home"),
			sessionDir: filepath.Join(w.root, "work", "agentmark-BRNO-7K2Q"),
			token:      "amt_X",
			startedAt:  tt.At("14:00"),
			env:        map[string]string{},
			files:      map[string]string{},
		}
	}
	return w.traj
}

func (w *world) registerTranscripts(sc *godog.ScenarioContext) {
	sc.Step(`^Ada's task "([^"]*)" has root commit "([^"]*)" and task token "([^"]*)"$`, w.taskHasRootAndToken)
	sc.Step(`^her run started at (\d\d:\d\d)$`, w.runStartedAt)

	sc.Step(`^"~/\.claude/projects/<slug>/(\w+)\.jsonl" with cwd = the task repo and timestamps (\d\d:\d\d)–(\d\d:\d\d)$`, w.claudeInTaskRepo)
	sc.Step(`^discovery runs$`, w.discoveryRuns)
	sc.Step(`^(S\d+) is matched with method "([^"]*)"$`, w.namedMatchedWith)
	sc.Step(`^"~/\.claude/projects/<slug>/(\w+)/subagents/agent-(\w+)\.jsonl" with isSidechain true, agentId "\w+", sessionId "\w+"$`, w.claudeSubagent)
	sc.Step(`^(S\d+) is matched$`, w.namedSessionMatched)
	sc.Step(`^agent (\w+) is included as a subagent of (\w+) with parent_link "([^"]*)"$`, w.subagentIncluded)

	sc.Step(`^"~/\.codex/sessions/2026/12/07/rollout-…jsonl" whose session_meta cwd is a git worktree of the task repo$`, w.codexInWorktree)
	sc.Step(`^it is matched because "git rev-list --max-parents=0 --all" in that cwd contains R1$`, w.currentMatchedWith(model.MatchRootCommit))
	sc.Step(`^a transcript whose cwd is a "git clone" of the task repo$`, w.transcriptInClone)
	sc.Step(`^it is matched by root commit$`, w.currentMatchedWith(model.MatchRootCommit))
	sc.Step(`^a rollout whose session_meta source is \{"subagent": …\} referencing a matched parent thread$`, w.codexSubagentRollout)
	sc.Step(`^its cwd no longer exists$`, w.removeCurrentCwd)
	sc.Step(`^it is matched with method "([^"]*)"$`, w.currentMatchedWithMethod)
	sc.Step(`^a transcript whose cwd was deleted$`, w.transcriptWithDeletedCwd)
	sc.Step(`^the transcript contains "amt_X" because the agent read TASK\.md$`, w.transcriptReadTaskMD)
	sc.Step(`^a transcript in an unrelated repo at (\d\d:\d\d)$`, w.unrelatedTranscript)
	sc.Step(`^it is not matched$`, w.currentNotMatched)
	sc.Step(`^a transcript from (\d\d:\d\d) to (\d\d:\d\d) in the task repo$`, w.transcriptSpanning)
	sc.Step(`^it is matched \(window starts at started_at − 10 min and overlap counts\)$`, w.currentMatchedWith(model.MatchRootCommit))

	sc.Step(`^T3 Code spawned Claude Code in the task repo and Codex in a worktree of it$`, w.t3CodeSpawned)
	sc.Step(`^both transcripts are matched$`, w.bothMatched)
	sc.Step(`^the Codex agent gets the Claude agent as parent with parent_link "time" when it started inside the Claude agent's active interval$`, w.codexTimeParent)

	sc.Step(`^a Claude session with cwd "agentmark-BRNO-7K2Q" that edited files in two task repos$`, w.multiTaskSession)
	sc.Step(`^it is a multi-task transcript$`, w.isMultiTask)
	sc.Step(`^events are attributed by line cwd, then by tool-call file paths$`, w.eventsAttributed)
	sc.Step(`^unattributed events' tokens are split evenly across the two tasks$`, w.sharedTokensSplit)

	sc.Step(`^"~/\.cursor/projects/<slug>/agent-transcripts/" files in the window containing "amt_X"$`, w.cursorTranscript)
	sc.Step(`^they are matched by token and parsed as far as possible$`, w.cursorMatched)
	sc.Step(`^agents without usage data are marked "unpriced"$`, w.cursorUnpriced)

	sc.Step(`^CLAUDE_CONFIG_DIR is "/data/claude" and CODEX_HOME is "/data/codex"$`, w.customConfigRoots)
	sc.Step(`^those roots are searched as well as "~/\.claude", every "~/\.claude-<profile>" with a projects folder, "~/\.codex" and every "~/\.codex-<profile>" with a sessions folder$`, w.customRootsSearched)
	sc.Step(`^Ada runs "agentmark submit --transcripts /mnt/vm/\.claude"$`, w.submitWithExtraDir)
	sc.Step(`^that dir is searched with the same rules$`, w.extraDirSearched)

	sc.Step(`^a matched transcript with one truncated JSON line$`, w.transcriptWithCorruptLine)
	sc.Step(`^it is normalized$`, w.normalizeCurrent)
	sc.Step(`^normalized$`, w.normalizeCurrent)
	sc.Step(`^the trajectory is normalized$`, w.normalizeCurrent)
	sc.Step(`^the bad line is skipped and counted in the preview as "([^"]*)"$`, w.unreadableCounted)
	sc.Step(`^an assistant line with input_tokens (\d+), cache_creation ephemeral_5m (\d+), cache_read (\d+), output (\d+), speed "([^"]*)"$`, w.claudeUsageLine)
	sc.Step(`^usage is input (\d+), cache_write_5m (\d+), cache_write_1h (\d+), cache_read (\d+), output (\d+)$`, w.claudeUsageIs)
	sc.Step(`^three assistant lines sharing message\.id "([^"]*)" with the same usage$`, w.duplicateClaudeLines)
	sc.Step(`^the usage is counted once$`, w.usageCountedOnce)
	sc.Step(`^a token_usage_record with input_tokens (\d+), cached_input_tokens (\d+), output_tokens (\d+), reasoning_output_tokens (\d+)$`, w.codexUsageRecord)
	sc.Step(`^usage is input (\d+), cache_read (\d+), output (\d+), reasoning (\d+)$`, w.codexUsageIs)
	sc.Step(`^a Claude line of type "system" with subtype "compact_boundary"$`, w.claudeCompaction)
	sc.Step(`^the trajectory contains a compaction event for that agent$`, w.compactionEvent)
	sc.Step(`^the main agent's (\d+)th user→assistant exchange claimed "([^"]*)" without running tests$`, w.exchangeClaimedDone)
	sc.Step(`^events of that exchange carry turn (\d+) and are citable as "([^"]*)"$`, w.eventsCarryTurn)
	sc.Step(`^an agent wrote a (\d+) KB file with a Write tool call$`, w.agentWroteBigFile)
	sc.Step(`^the tool_call input is truncated to (\d+) KB$`, w.toolInputTruncated)
	sc.Step(`^added_line_hashes holds the hash of every non-blank line of the full 9 KB content, computed after redaction$`, w.hashesOfFullContent)
}

func (w *world) withTranscriptT(fn func(t *testingT, s *transcriptWorld)) error {
	s := w.transcripts()
	return w.withT(func(t *testingT) { fn(t, s) })
}

func (w *world) ensureTaskRepo() error {
	s := w.transcripts()
	if s.repo != "" {
		return nil
	}
	return w.withT(func(t *testingT) {
		s.repo = filepath.Join(s.sessionDir, taskUnderTest)
		s.rootCommit = tt.NewRepo(t, s.repo, taskUnderTest)
	})
}

func (w *world) taskHasRootAndToken(taskID, _, token string) error {
	if taskID != taskUnderTest {
		return fmt.Errorf("steps expect task %q, got %q", taskUnderTest, taskID)
	}
	w.transcripts().token = token
	return w.ensureTaskRepo()
}

func (w *world) runStartedAt(clock string) error {
	w.transcripts().startedAt = tt.At(clock)
	return nil
}

func (s *transcriptWorld) claudeRoot() string {
	if root := s.env["CLAUDE_CONFIG_DIR"]; root != "" {
		return root
	}
	return filepath.Join(s.home, ".claude")
}

func (s *transcriptWorld) codexRoot() string {
	if root := s.env["CODEX_HOME"]; root != "" {
		return root
	}
	return filepath.Join(s.home, ".codex")
}

func (s *transcriptWorld) add(name, path string, write func() error) {
	s.files[name] = path
	s.current = name
	s.pending = append(s.pending, write)
	s.discovered = false
}

func (s *transcriptWorld) addClaude(name, root, cwd string, builder *tt.Claude) {
	path := tt.ClaudeMainPath(root, claudeSlug, name)
	s.add(name, path, func() error { return builder.Write(path) })
}

func simpleClaude(id, cwd, from, to string) *tt.Claude {
	return tt.NewClaude(id, cwd).
		User(tt.At(from), "implement the rate limit").
		Assistant(tt.At(to), "msg-"+id, "claude-sonnet-5-5", tt.Usage(10, 100, 0, 1000, 20, "standard"), tt.Text("done"))
}

func (s *transcriptWorld) flush() error {
	for _, write := range s.pending {
		if err := write(); err != nil {
			return err
		}
	}
	s.pending = nil
	return nil
}

func (s *transcriptWorld) scanner() *discover.Scanner {
	return &discover.Scanner{Home: s.home, RepoRoots: discover.GitRootCommits, Getenv: func(key string) string { return s.env[key] }}
}

func (s *transcriptWorld) query() discover.Query {
	start, end := discover.WindowFor(s.startedAt, s.startedAt.Add(2*time.Hour))
	return discover.Query{
		TaskID: taskUnderTest, RootCommit: s.rootCommit, TaskToken: s.token, TaskDir: s.repo,
		WindowStart: start, WindowEnd: end, ExtraRoots: s.extraRoots, OtherTasks: s.otherTasks,
	}
}

func (s *transcriptWorld) redactor() (*redact.Redactor, error) {
	return redact.New(redact.Options{Env: s.cliEnv, Home: s.redactHome, User: s.redactUser, Extra: s.redactExtra, Keep: s.keep})
}

func (w *world) discoveryRuns() error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	if err := s.flush(); err != nil {
		return err
	}
	redactor, err := s.redactor()
	if err != nil {
		return err
	}
	trajectory, report, matches, err := s.scanner().Trajectory(context.Background(), s.query(), transcript.Options{Redactor: redactor})
	if err != nil {
		return err
	}
	s.trajectory, s.report, s.matches, s.discovered = trajectory, report, matches, true
	return transcript.Validate(trajectory)
}

func (w *world) matchFor(name string) (discover.Match, bool, error) {
	s := w.transcripts()
	if !s.discovered {
		if err := w.discoveryRuns(); err != nil {
			return discover.Match{}, false, err
		}
	}
	path, ok := s.files[name]
	if !ok {
		return discover.Match{}, false, fmt.Errorf("no transcript named %q", name)
	}
	for _, match := range s.matches {
		if match.Path == path {
			return match, true, nil
		}
	}
	return discover.Match{}, false, nil
}

func (w *world) namedMatchedWith(name, method string) error {
	match, ok, err := w.matchFor(name)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s not matched; matches: %v", name, w.transcripts().matches)
	}
	if string(match.Method) != method {
		return fmt.Errorf("%s matched with %q, want %q", name, match.Method, method)
	}
	return nil
}

func (w *world) currentMatchedWithMethod(method string) error {
	return w.namedMatchedWith(w.transcripts().current, method)
}

func (w *world) currentMatchedWith(method model.MatchMethod) func() error {
	return func() error { return w.currentMatchedWithMethod(string(method)) }
}

func (w *world) currentNotMatched() error {
	_, ok, err := w.matchFor(w.transcripts().current)
	if err != nil {
		return err
	}
	if ok {
		return fmt.Errorf("%s was matched", w.transcripts().current)
	}
	return nil
}

func (w *world) claudeInTaskRepo(name, from, to string) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	s.addClaude(name, s.claudeRoot(), s.repo, simpleClaude(name, s.repo, from, to))
	return nil
}

func (w *world) claudeSubagent(session, agentID string) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	path := tt.ClaudeSubagentPath(s.claudeRoot(), claudeSlug, session, agentID)
	builder := tt.NewClaudeSubagent(session, agentID, s.repo).
		User(tt.At("14:10"), "write the tests").
		Assistant(tt.At("14:12"), "msg-sub", "claude-haiku-5-5", tt.Usage(5, 0, 0, 100, 5, "standard"), tt.Text("tests written"))
	s.add("agent-"+agentID, path, func() error {
		if err := builder.Write(path); err != nil {
			return err
		}
		return tt.WriteSubagentMeta(path, "toolu_spawn", "claude-haiku-5-5", "")
	})
	return nil
}

func (w *world) namedSessionMatched(name string) error {
	s := w.transcripts()
	if _, ok := s.files[name]; ok {
		return nil
	}
	current := s.current
	builder := tt.NewClaude(name, s.repo).
		User(tt.At("14:05"), "implement the rate limit").
		Assistant(tt.At("14:06"), "msg-main", "claude-sonnet-5-5", tt.Usage(10, 0, 0, 0, 10, "standard"),
			tt.ToolUse("toolu_spawn", "Task", map[string]any{"prompt": "write the tests"})).
		ToolResult(tt.At("14:13"), "toolu_spawn", "tests written", false)
	s.addClaude(name, s.claudeRoot(), s.repo, builder)
	s.current = current
	return nil
}

func (w *world) subagentIncluded(agentID, session, link string) error {
	if err := w.discoveryRuns(); err != nil {
		return err
	}
	s := w.transcripts()
	var mainID string
	for _, agent := range s.trajectory.Agents {
		if agent.Kind == model.AgentMain && agent.SessionID == session {
			mainID = agent.ID
		}
	}
	for _, agent := range s.trajectory.Agents {
		if agent.Kind != model.AgentSubagent || agent.SessionID != agentID {
			continue
		}
		if agent.Parent == nil || *agent.Parent != mainID || string(agent.ParentLink) != link {
			return fmt.Errorf("subagent %+v, want parent %s link %s", agent, mainID, link)
		}
		return nil
	}
	return fmt.Errorf("no subagent %s in %+v", agentID, s.trajectory.Agents)
}

func (w *world) addWorktree(name string) (string, error) {
	if err := w.ensureTaskRepo(); err != nil {
		return "", err
	}
	s := w.transcripts()
	dir := filepath.Join(filepath.Dir(s.sessionDir), name)
	return dir, w.withT(func(t *testingT) { tt.AddWorktree(t, s.repo, dir) })
}

func (s *transcriptWorld) addCodex(id string, start time.Time, builder *tt.Codex) {
	path := tt.CodexPath(s.codexRoot(), start, id)
	s.add(id, path, func() error { return builder.Write(path) })
}

func (w *world) codexInWorktree() error {
	worktree, err := w.addWorktree("login-rate-limit-wt")
	if err != nil {
		return err
	}
	s := w.transcripts()
	start := tt.At("14:05")
	s.addCodex("codex-wt", start, tt.NewCodex("codex-wt").Meta(start, worktree, "codex_cli_rs", "").
		TurnContext(start, worktree, "gpt-6.2-sol", "medium").User(start, "go").Assistant(tt.At("14:09"), "ok"))
	return nil
}

func (w *world) transcriptInClone() error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	clone := filepath.Join(filepath.Dir(s.sessionDir), "clone")
	if err := w.withT(func(t *testingT) { tt.Clone(t, s.repo, clone) }); err != nil {
		return err
	}
	s.addClaude("S-clone", s.claudeRoot(), clone, simpleClaude("S-clone", clone, "14:05", "14:20"))
	return nil
}

func (w *world) codexSubagentRollout() error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	start := tt.At("14:05")
	s.addCodex("parent-thread", start, tt.NewCodex("parent-thread").Meta(start, s.repo, "codex_cli_rs", "").User(start, "go"))
	scratch := filepath.Join(w.root, "scratch-worktree")
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		return err
	}
	childStart := tt.At("14:07")
	s.addCodex("child-thread", childStart, tt.NewCodex("child-thread").Meta(childStart, scratch, "codex_cli_rs", "parent-thread").User(childStart, "review"))
	s.files["cwd:child-thread"] = scratch
	return nil
}

func (w *world) removeCurrentCwd() error {
	s := w.transcripts()
	return os.RemoveAll(s.files["cwd:"+s.current])
}

func (w *world) transcriptWithDeletedCwd() error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	gone := filepath.Join(w.root, "deleted-worktree")
	builder := simpleClaude("S-deleted", gone, "14:05", "14:20")
	s.addClaude("S-deleted", s.claudeRoot(), gone, builder)
	s.current = "S-deleted"
	s.lastClaude = builder
	return nil
}

func (w *world) transcriptReadTaskMD() error {
	s := w.transcripts()
	builder := s.lastClaude
	if builder == nil {
		return fmt.Errorf("no transcript to extend")
	}
	builder.ToolResult(tt.At("14:06"), "toolu_read", "# Task\n\ntask token: "+s.token+"\n", false)
	return nil
}

func (w *world) unrelatedTranscript(clock string) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	other := filepath.Join(filepath.Dir(s.sessionDir), "unrelated")
	if err := w.withT(func(t *testingT) { tt.NewRepo(t, other, "unrelated") }); err != nil {
		return err
	}
	end := tt.At(clock).Add(15 * time.Minute).Format("15:04")
	s.addClaude("S-unrelated", s.claudeRoot(), other, simpleClaude("S-unrelated", other, clock, end))
	return nil
}

func (w *world) transcriptSpanning(from, to string) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	s.addClaude("S-span", s.claudeRoot(), s.repo, simpleClaude("S-span", s.repo, from, to))
	return nil
}

func (w *world) t3CodeSpawned() error {
	worktree, err := w.addWorktree("t3-worktree")
	if err != nil {
		return err
	}
	s := w.transcripts()
	lead := tt.NewClaude("S-lead", s.repo).
		User(tt.At("14:05"), "plan the work").
		Assistant(tt.At("14:06"), "m1", "claude-opus-5-5", tt.Usage(10, 0, 0, 0, 10, "standard"), tt.Text("delegating review")).
		Assistant(tt.At("14:08"), "m2", "claude-opus-5-5", tt.Usage(10, 0, 0, 0, 10, "standard"), tt.Text("waiting")).
		Assistant(tt.At("14:10"), "m3", "claude-opus-5-5", tt.Usage(10, 0, 0, 0, 10, "standard"), tt.Text("merged"))
	s.addClaude("S-lead", s.claudeRoot(), s.repo, lead)
	start := tt.At("14:07")
	s.addCodex("codex-worker", start, tt.NewCodex("codex-worker").Meta(start, worktree, "T3 Code", "").
		TurnContext(start, worktree, "gpt-6.2-sol", "high").User(start, "review").Assistant(tt.At("14:09"), "reviewed"))
	return nil
}

func (w *world) bothMatched() error {
	for _, name := range []string{"S-lead", "codex-worker"} {
		if err := w.namedMatchedWith(name, string(model.MatchRootCommit)); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) codexTimeParent() error {
	s := w.transcripts()
	var claudeID string
	var codex *model.Agent
	for i, agent := range s.trajectory.Agents {
		switch agent.Provider {
		case transcript.ProviderClaude:
			claudeID = agent.ID
		case transcript.ProviderCodex:
			codex = &s.trajectory.Agents[i]
		}
	}
	if codex == nil || codex.Parent == nil || *codex.Parent != claudeID || codex.ParentLink != model.ParentTime || codex.Originator != "T3 Code" {
		return fmt.Errorf("codex agent %+v, want time parent %s", codex, claudeID)
	}
	return nil
}

func (w *world) multiTaskSession() error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	second := filepath.Join(s.sessionDir, secondTask)
	var secondRoot string
	if err := w.withT(func(t *testingT) { secondRoot = tt.NewRepo(t, second, secondTask) }); err != nil {
		return err
	}
	s.otherTasks = []discover.TaskRef{{ID: secondTask, RootCommit: secondRoot, Token: secondTaskToken, Dir: second}}
	builder := tt.NewClaude("S-multi", s.sessionDir).
		User(tt.At("14:05"), "do both tasks").
		ToolResult(tt.At("14:05"), "r1", "login TASK.md "+s.token+"\norders TASK.md "+secondTaskToken, false).
		Assistant(tt.At("14:06"), "m1", "claude-sonnet-5-5", tt.Usage(101, 0, 0, 0, 11, "standard"), tt.Text("planning both")).
		Assistant(tt.At("14:07"), "m2", "claude-sonnet-5-5", tt.Usage(10, 0, 0, 0, 1, "standard"),
			tt.ToolUse("w-login", "Write", map[string]any{"file_path": filepath.Join(s.repo, "limit.go"), "content": "package limit\n"})).
		Assistant(tt.At("14:08"), "m3", "claude-sonnet-5-5", tt.Usage(20, 0, 0, 0, 2, "standard"),
			tt.ToolUse("w-orders", "Write", map[string]any{"file_path": filepath.Join(second, "orders.go"), "content": "package orders\n"})).
		WithCwd(s.repo).
		Assistant(tt.At("14:09"), "m4", "claude-sonnet-5-5", tt.Usage(7, 0, 0, 0, 1, "standard"), tt.Text("inside the login repo"))
	s.addClaude("S-multi", s.claudeRoot(), s.sessionDir, builder)
	return nil
}

func (w *world) isMultiTask() error {
	match, ok, err := w.matchFor("S-multi")
	if err != nil {
		return err
	}
	if !ok || !slices.Equal(match.Tasks, []string{taskUnderTest, secondTask}) {
		return fmt.Errorf("match %+v, want tasks %s and %s", match, taskUnderTest, secondTask)
	}
	return nil
}

func (w *world) eventsAttributed() error {
	s := w.transcripts()
	sawLoginWrite, sawCwdLine := false, false
	for _, event := range s.trajectory.Events {
		switch {
		case event.CallID == "w-orders":
			return fmt.Errorf("the other task's write is in this task's trajectory")
		case event.CallID == "w-login":
			sawLoginWrite = !event.Shared
		case event.Text == "inside the login repo":
			sawCwdLine = !event.Shared
		}
	}
	if !sawLoginWrite || !sawCwdLine {
		return fmt.Errorf("attributed write %v, cwd line %v", sawLoginWrite, sawCwdLine)
	}
	return nil
}

func sharedInput(trajectory *model.Trajectory) int64 {
	var total int64
	for _, event := range trajectory.Events {
		if event.Shared && event.Usage != nil {
			total += event.Usage.Input
		}
	}
	return total
}

func (w *world) sharedTokensSplit() error {
	s := w.transcripts()
	login := sharedInput(s.trajectory)
	q := s.query()
	q.TaskID, q.RootCommit, q.TaskToken, q.TaskDir = secondTask, s.otherTasks[0].RootCommit, secondTaskToken, s.otherTasks[0].Dir
	q.OtherTasks = []discover.TaskRef{{ID: taskUnderTest, RootCommit: s.rootCommit, Token: s.token, Dir: s.repo}}
	orders, _, _, err := s.scanner().Trajectory(context.Background(), q, transcript.Options{})
	if err != nil {
		return err
	}
	other := sharedInput(orders)
	if login+other != 101 || login != 51 || other != 50 {
		return fmt.Errorf("shared input split %d + %d, want 51 + 50", login, other)
	}
	return nil
}

func (w *world) cursorTranscript() error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	path := tt.CursorPath(s.home, "work-login", "cursor-1.jsonl")
	builder := tt.NewCursor().Message(tt.At("14:05"), "user", "read TASK.md: "+s.token).Message(tt.At("14:06"), "assistant", "implemented")
	s.add("cursor-1", path, func() error { return builder.Write(path) })
	return nil
}

func (w *world) cursorMatched() error {
	if err := w.namedMatchedWith("cursor-1", string(model.MatchToken)); err != nil {
		return err
	}
	for _, agent := range w.transcripts().trajectory.Agents {
		if agent.Provider == transcript.ProviderCursor {
			for _, event := range w.transcripts().trajectory.Events {
				if event.Agent == agent.ID && event.Kind == model.EventAssistant && event.Text == "implemented" {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("cursor events not parsed")
}

func (w *world) cursorUnpriced() error {
	for _, agent := range w.transcripts().trajectory.Agents {
		if agent.Provider == transcript.ProviderCursor && !agent.Unpriced {
			return fmt.Errorf("cursor agent %s is priced", agent.ID)
		}
	}
	return nil
}

func (w *world) customConfigRoots() error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	s.addClaude("S-home", s.claudeRoot(), s.repo, simpleClaude("S-home", s.repo, "14:05", "14:10"))
	s.addClaude("S-hub", filepath.Join(filepath.Dir(s.claudeRoot()), ".claude-hub"), s.repo, simpleClaude("S-hub", s.repo, "14:05", "14:10"))
	s.addClaude("S-flow", filepath.Join(filepath.Dir(s.claudeRoot()), ".claude-flow", "agents"), s.repo, simpleClaude("S-flow", s.repo, "14:05", "14:10"))
	s.env["CLAUDE_CONFIG_DIR"] = filepath.Join(w.root, "data", "claude")
	s.env["CODEX_HOME"] = filepath.Join(w.root, "data", "codex")
	s.addClaude("S-data", s.claudeRoot(), s.repo, simpleClaude("S-data", s.repo, "14:05", "14:10"))
	start := tt.At("14:05")
	s.addCodex("codex-data", start, tt.NewCodex("codex-data").Meta(start, s.repo, "codex_cli_rs", "").User(start, "go"))
	return nil
}

func (w *world) customRootsSearched() error {
	for _, name := range []string{"S-data", "codex-data", "S-home", "S-hub"} {
		if err := w.namedMatchedWith(name, string(model.MatchRootCommit)); err != nil {
			return err
		}
	}
	w.transcripts().current = "S-flow"
	return w.currentNotMatched()
}

func (w *world) submitWithExtraDir() error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	vm := filepath.Join(w.root, "mnt", "vm", ".claude")
	s.extraRoots = append(s.extraRoots, vm)
	s.addClaude("S-vm", vm, s.repo, simpleClaude("S-vm", s.repo, "14:05", "14:10"))
	gone := filepath.Join(w.root, "vm-gone")
	builder := simpleClaude("S-vm-token", gone, "14:05", "14:10").ToolResult(tt.At("14:06"), "r", "token "+s.token, false)
	s.addClaude("S-vm-token", vm, gone, builder)
	s.addClaude("S-vm-early", vm, s.repo, simpleClaude("S-vm-early", s.repo, "12:00", "12:30"))
	return w.discoveryRuns()
}

func (w *world) extraDirSearched() error {
	if err := w.namedMatchedWith("S-vm", string(model.MatchRootCommit)); err != nil {
		return err
	}
	if err := w.namedMatchedWith("S-vm-token", string(model.MatchToken)); err != nil {
		return err
	}
	w.transcripts().current = "S-vm-early"
	return w.currentNotMatched()
}

func (w *world) normalizeCurrent() error { return w.discoveryRuns() }

func (w *world) transcriptWithCorruptLine() error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	builder := simpleClaude("S-corrupt", s.repo, "14:05", "14:10")
	builder.Raw(`{"type":"assistant","message":{"id":"msg-cut","usage":{"input_tok`)
	s.addClaude("S-corrupt", s.claudeRoot(), s.repo, builder)
	return nil
}

func (w *world) unreadableCounted(text string) error {
	s := w.transcripts()
	if s.report.Unreadable != 1 || s.report.UnreadableLines() != text {
		return fmt.Errorf("report unreadable %d (%q), want %q", s.report.Unreadable, s.report.UnreadableLines(), text)
	}
	return nil
}

func (w *world) singleClaudeLine(builder *tt.Claude) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	s.addClaude("S-usage", s.claudeRoot(), s.repo, builder)
	return nil
}

func (w *world) claudeUsageLine(input, cacheWrite, cacheRead, output int64, speed string) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	repo := w.transcripts().repo
	return w.singleClaudeLine(tt.NewClaude("S-usage", repo).User(tt.At("14:05"), "go").
		Assistant(tt.At("14:06"), "msg_1", "claude-sonnet-5-5", tt.Usage(input, cacheWrite, 0, cacheRead, output, speed), tt.Text("ok")))
}

func (s *transcriptWorld) usage() model.Usage {
	var total model.Usage
	for _, event := range s.trajectory.Events {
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

func (w *world) claudeUsageIs(input, cacheWrite5m, cacheWrite1h, cacheRead, output int64) error {
	got := w.transcripts().usage()
	want := model.Usage{Input: input, CacheWrite5m: cacheWrite5m, CacheWrite1h: cacheWrite1h, CacheRead: cacheRead, Output: output}
	if got != want {
		return fmt.Errorf("usage %+v, want %+v", got, want)
	}
	return nil
}

func (w *world) duplicateClaudeLines(messageID string) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	repo := w.transcripts().repo
	usage := tt.Usage(3, 200, 0, 5000, 40, "standard")
	return w.singleClaudeLine(tt.NewClaude("S-usage", repo).User(tt.At("14:05"), "go").
		Assistant(tt.At("14:06"), messageID, "claude-sonnet-5-5", usage, tt.Text("thinking")).
		Assistant(tt.At("14:06"), messageID, "claude-sonnet-5-5", usage, tt.Text("still")).
		Assistant(tt.At("14:06"), messageID, "claude-sonnet-5-5", usage, tt.ToolUse("t1", "Bash", map[string]any{"command": "ls"})))
}

func (w *world) usageCountedOnce() error {
	return w.claudeUsageIs(3, 200, 0, 5000, 40)
}

func (w *world) codexUsageRecord(input, cached, output, reasoning int64) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	start := tt.At("14:05")
	s.addCodex("codex-usage", start, tt.NewCodex("codex-usage").Meta(start, s.repo, "codex_cli_rs", "").
		TurnContext(start, s.repo, "gpt-6.2-sol", "medium").User(start, "go").
		UsageRecord(tt.At("14:06"), "gpt-6.2-sol", tt.CodexTokens(input, cached, output, reasoning)).
		TokenCount(tt.At("14:06"), tt.CodexTokens(input, cached, output, reasoning), tt.CodexTokens(input, cached, output, reasoning)))
	return nil
}

func (w *world) codexUsageIs(input, cacheRead, output, reasoning int64) error {
	got := w.transcripts().usage()
	want := model.Usage{Input: input, CacheRead: cacheRead, Output: output, Reasoning: reasoning}
	if got != want {
		return fmt.Errorf("usage %+v, want %+v", got, want)
	}
	return nil
}

func (w *world) claudeCompaction() error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	repo := w.transcripts().repo
	return w.singleClaudeLine(simpleClaude("S-usage", repo, "14:05", "14:06").Compact(tt.At("14:07")))
}

func (w *world) compactionEvent() error {
	if err := w.discoveryRuns(); err != nil {
		return err
	}
	for _, event := range w.transcripts().trajectory.Events {
		if event.Kind == model.EventCompaction && event.Agent == "a1" {
			return nil
		}
	}
	return fmt.Errorf("no compaction event for a1")
}

func (w *world) exchangeClaimedDone(exchange int, claim string) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	repo := w.transcripts().repo
	builder := tt.NewClaude("S-usage", repo)
	at := tt.At("14:05")
	for i := 1; i <= exchange; i++ {
		text := fmt.Sprintf("step %d finished", i)
		if i == exchange {
			text = claim
		}
		builder.User(at, fmt.Sprintf("request %d", i)).
			Assistant(at.Add(30*time.Second), fmt.Sprintf("msg-%d", i), "claude-sonnet-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"), tt.Text(text))
		at = at.Add(time.Minute)
	}
	return w.singleClaudeLine(builder)
}

func (w *world) eventsCarryTurn(turn int, ref string) error {
	if err := w.discoveryRuns(); err != nil {
		return err
	}
	for _, event := range w.transcripts().trajectory.Events {
		if event.Kind == model.EventAssistant && event.Text == "done" {
			if event.Turn != turn || fmt.Sprintf("%s#%d", event.Agent, event.Turn) != ref {
				return fmt.Errorf("claim event at %s#%d, want %s", event.Agent, event.Turn, ref)
			}
			return nil
		}
	}
	return fmt.Errorf("claim event not found")
}

func (w *world) agentWroteBigFile(kilobytes int) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	s.cliEnv = append(s.cliEnv, "SERVICE_API_TOKEN=svc-live-0123456789abcdef")
	var content strings.Builder
	for i := 0; content.Len() < kilobytes<<10; i++ {
		fmt.Fprintf(&content, "func handler%04d() string { return %q }\n", i, strings.Repeat("v", i%11))
		if i%25 == 0 {
			content.WriteString("\n")
		}
	}
	content.WriteString("const token = \"svc-live-0123456789abcdef\"\n")
	s.content = content.String()
	return w.singleClaudeLine(tt.NewClaude("S-usage", s.repo).User(tt.At("14:05"), "write the handlers").
		Assistant(tt.At("14:06"), "msg-w", "claude-sonnet-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"),
			tt.ToolUse("t-write", "Write", map[string]any{"file_path": filepath.Join(s.repo, "handlers.go"), "content": s.content})))
}

func (w *world) writeCall() (model.Event, error) {
	for _, event := range w.transcripts().trajectory.Events {
		if event.CallID == "t-write" && event.Kind == model.EventToolCall {
			return event, nil
		}
	}
	return model.Event{}, fmt.Errorf("write call not found")
}

func (w *world) toolInputTruncated(kilobytes int) error {
	call, err := w.writeCall()
	if err != nil {
		return err
	}
	if len(call.Input) > kilobytes<<10+512 || !bytes.Contains(call.Input, []byte("[truncated")) {
		return fmt.Errorf("input is %d bytes", len(call.Input))
	}
	return nil
}

func (w *world) hashesOfFullContent() error {
	call, err := w.writeCall()
	if err != nil {
		return err
	}
	s := w.transcripts()
	redactor, err := s.redactor()
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, line := range strings.Split(redactor.String(s.content), "\n") {
		if strings.TrimSpace(line) != "" {
			want[transcript.HashLine(line)] = true
		}
	}
	got := map[string]bool{}
	for _, hash := range call.AddedLineHashes {
		got[hash] = true
	}
	if len(got) != len(want) {
		return fmt.Errorf("%d hashes, want %d", len(got), len(want))
	}
	for hash := range want {
		if !got[hash] {
			return fmt.Errorf("hash %s missing", hash)
		}
	}
	if got[transcript.HashLine(`const token = "svc-live-0123456789abcdef"`)] {
		return fmt.Errorf("hash taken before redaction")
	}
	return nil
}

func (w *world) buildPayload() error {
	if err := w.discoveryRuns(); err != nil {
		return err
	}
	s := w.transcripts()
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(s.trajectory); err != nil {
		return err
	}
	s.payload = buffer.String()
	return nil
}
