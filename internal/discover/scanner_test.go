package discover_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Barney241/agentmark/internal/discover"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/transcript"
	tt "github.com/Barney241/agentmark/internal/transcripttest"
)

type fixture struct {
	home    string
	repo    string
	root    string
	scanner *discover.Scanner
	env     map[string]string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	base := t.TempDir()
	f := &fixture{home: filepath.Join(base, "home"), repo: filepath.Join(base, "work", "login-rate-limit"), env: map[string]string{}}
	f.root = tt.NewRepo(t, f.repo, "login-rate-limit")
	f.scanner = &discover.Scanner{Home: f.home, RepoRoots: discover.GitRootCommits, Getenv: func(key string) string { return f.env[key] }}
	return f
}

func (f *fixture) query() discover.Query {
	start, end := discover.WindowFor(tt.At("14:00"), tt.At("15:00"))
	return discover.Query{TaskID: "login-rate-limit", RootCommit: f.root, TaskToken: "amt_X1y2Z3", WindowStart: start, WindowEnd: end, TaskDir: f.repo}
}

func (f *fixture) find(t *testing.T, q discover.Query) map[string]discover.Match {
	t.Helper()
	matches, err := f.scanner.Find(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	bySession := map[string]discover.Match{}
	for _, m := range matches {
		key := m.SessionID
		if m.Subagent && m.Provider == transcript.ProviderClaude {
			key += "/" + filepath.Base(m.Path)
		}
		bySession[key] = m
	}
	return bySession
}

func claudeSession(t *testing.T, root, id, cwd string, from, to string) {
	t.Helper()
	if err := tt.NewClaude(id, cwd).
		User(tt.At(from), "work").
		Assistant(tt.At(to), "m-"+id, "claude-sonnet-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"), tt.Text("ok")).
		Write(tt.ClaudeMainPath(root, "-slug", id)); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeMainAndSubagentMatch(t *testing.T) {
	f := newFixture(t)
	claudeRoot := filepath.Join(f.home, ".claude")
	claudeSession(t, claudeRoot, "S1", f.repo, "14:05", "14:30")
	subPath := tt.ClaudeSubagentPath(claudeRoot, "-slug", "S1", "a1")
	if err := tt.NewClaudeSubagent("S1", "a1", "/gone").User(tt.At("14:10"), "sub").Write(subPath); err != nil {
		t.Fatal(err)
	}
	found := f.find(t, f.query())
	if found["S1"].Method != model.MatchRootCommit {
		t.Fatalf("S1: %+v", found)
	}
	if sub := found["S1/agent-a1.jsonl"]; sub.Method != model.MatchParent || !sub.Subagent {
		t.Fatalf("subagent: %+v", found)
	}
}

func TestWorktreeAndCloneMatchByRootCommit(t *testing.T) {
	f := newFixture(t)
	worktree := filepath.Join(filepath.Dir(f.repo), "wt")
	tt.AddWorktree(t, f.repo, worktree)
	clone := filepath.Join(filepath.Dir(f.repo), "clone")
	tt.Clone(t, f.repo, clone)
	codexRoot := filepath.Join(f.home, ".codex")
	if err := tt.NewCodex("cx-wt").Meta(tt.At("14:05"), worktree, "codex_cli_rs", "").User(tt.At("14:06"), "go").
		Write(tt.CodexPath(codexRoot, tt.At("14:05"), "cx-wt")); err != nil {
		t.Fatal(err)
	}
	claudeSession(t, filepath.Join(f.home, ".claude"), "S-clone", clone, "14:05", "14:20")
	found := f.find(t, f.query())
	if found["cx-wt"].Method != model.MatchRootCommit || found["S-clone"].Method != model.MatchRootCommit {
		t.Fatalf("found: %+v", found)
	}
}

func TestCodexSubagentWithDeletedCwdMatchesByParent(t *testing.T) {
	f := newFixture(t)
	codexRoot := filepath.Join(f.home, ".codex")
	if err := tt.NewCodex("parent").Meta(tt.At("14:05"), f.repo, "codex_cli_rs", "").User(tt.At("14:05"), "go").
		Write(tt.CodexPath(codexRoot, tt.At("14:05"), "parent")); err != nil {
		t.Fatal(err)
	}
	if err := tt.NewCodex("child").Meta(tt.At("14:07"), filepath.Join(f.home, "deleted"), "codex_cli_rs", "parent").User(tt.At("14:07"), "sub").
		Write(tt.CodexPath(codexRoot, tt.At("14:07"), "child")); err != nil {
		t.Fatal(err)
	}
	found := f.find(t, f.query())
	if found["child"].Method != model.MatchParent || found["child"].Parent != "parent" {
		t.Fatalf("child: %+v", found)
	}
}

func TestDeletedWorktreeFallsBackToToken(t *testing.T) {
	f := newFixture(t)
	claudeRoot := filepath.Join(f.home, ".claude")
	if err := tt.NewClaude("S-tok", filepath.Join(f.home, "gone")).
		User(tt.At("14:05"), "read TASK.md").
		ToolResult(tt.At("14:06"), "t1", "# Task\ntoken: amt_X1y2Z3", false).
		Write(tt.ClaudeMainPath(claudeRoot, "-gone", "S-tok")); err != nil {
		t.Fatal(err)
	}
	if found := f.find(t, f.query()); found["S-tok"].Method != model.MatchToken {
		t.Fatalf("found: %+v", found)
	}
}

func TestWindowRules(t *testing.T) {
	f := newFixture(t)
	other := filepath.Join(filepath.Dir(f.repo), "unrelated")
	tt.NewRepo(t, other, "unrelated")
	claudeRoot := filepath.Join(f.home, ".claude")
	claudeSession(t, claudeRoot, "S-early", f.repo, "13:00", "13:20")
	claudeSession(t, claudeRoot, "S-unrelated", other, "14:05", "14:20")
	claudeSession(t, claudeRoot, "S-overlap", f.repo, "13:55", "14:20")
	found := f.find(t, f.query())
	if _, ok := found["S-early"]; ok {
		t.Fatal("matched a transcript before the window")
	}
	if _, ok := found["S-unrelated"]; ok {
		t.Fatal("matched an unrelated repo")
	}
	if found["S-overlap"].Method != model.MatchRootCommit {
		t.Fatalf("overlap: %+v", found)
	}
}

func TestOldMtimeIsSkippedBeforeParsing(t *testing.T) {
	f := newFixture(t)
	claudeRoot := filepath.Join(f.home, ".claude")
	claudeSession(t, claudeRoot, "S-old", f.repo, "14:05", "14:20")
	path := tt.ClaudeMainPath(claudeRoot, "-slug", "S-old")
	old := tt.At("12:00")
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.find(t, f.query())["S-old"]; ok {
		t.Fatal("old mtime matched")
	}
}

func TestT3CodeMultiProviderStitching(t *testing.T) {
	f := newFixture(t)
	worktree := filepath.Join(filepath.Dir(f.repo), "t3-wt")
	tt.AddWorktree(t, f.repo, worktree)
	claudeRoot := filepath.Join(f.home, ".claude")
	if err := tt.NewClaude("lead", f.repo).
		User(tt.At("14:05"), "plan").
		Assistant(tt.At("14:06"), "m1", "claude-opus-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"), tt.Text("delegate")).
		Assistant(tt.At("14:08"), "m2", "claude-opus-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"), tt.Text("wait")).
		Assistant(tt.At("14:10"), "m3", "claude-opus-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"), tt.Text("merge")).
		Write(tt.ClaudeMainPath(claudeRoot, "-slug", "lead")); err != nil {
		t.Fatal(err)
	}
	codexRoot := filepath.Join(f.home, ".codex")
	if err := tt.NewCodex("worker").Meta(tt.At("14:07"), worktree, "T3 Code", "").
		User(tt.At("14:07"), "review").Assistant(tt.At("14:09"), "ok").
		Write(tt.CodexPath(codexRoot, tt.At("14:07"), "worker")); err != nil {
		t.Fatal(err)
	}
	q := f.query()
	trajectory, _, matches, err := f.scanner.Trajectory(context.Background(), q, transcript.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 {
		t.Fatalf("matches: %+v", matches)
	}
	var codex model.Agent
	for _, agent := range trajectory.Agents {
		if agent.Provider == transcript.ProviderCodex {
			codex = agent
		}
	}
	if codex.Originator != "T3 Code" || codex.Parent == nil || *codex.Parent != "a1" || codex.ParentLink != model.ParentTime {
		t.Fatalf("codex agent: %+v", codex)
	}
}

func TestCustomRootsAndExtraDirs(t *testing.T) {
	f := newFixture(t)
	dataClaude := filepath.Join(filepath.Dir(f.home), "data", "claude")
	dataCodex := filepath.Join(filepath.Dir(f.home), "data", "codex")
	f.env["CLAUDE_CONFIG_DIR"] = dataClaude
	f.env["CODEX_HOME"] = dataCodex
	claudeSession(t, dataClaude, "S-custom", f.repo, "14:05", "14:10")
	claudeSession(t, filepath.Join(f.home, ".claude"), "S-home", f.repo, "14:05", "14:10")
	if err := tt.NewCodex("cx-custom").Meta(tt.At("14:05"), f.repo, "codex_cli_rs", "").User(tt.At("14:05"), "go").
		Write(tt.CodexPath(dataCodex, tt.At("14:05"), "cx-custom")); err != nil {
		t.Fatal(err)
	}
	vm := filepath.Join(filepath.Dir(f.home), "mnt", "vm", ".claude")
	claudeSession(t, vm, "S-vm", f.repo, "14:05", "14:10")
	loose := filepath.Join(filepath.Dir(f.home), "loose")
	claudeSession(t, loose, "S-loose", f.repo, "14:05", "14:10")
	f.env[discover.TranscriptDirsEnv] = loose
	q := f.query()
	q.ExtraRoots = []string{vm}
	found := f.find(t, q)
	for _, id := range []string{"S-custom", "S-home", "cx-custom", "S-vm", "S-loose"} {
		if found[id].Method != model.MatchRootCommit {
			t.Errorf("%s not matched: %+v", id, found)
		}
	}
}

func TestEveryAgentProfileInHomeIsSearched(t *testing.T) {
	f := newFixture(t)
	for _, dir := range []string{".claude/projects", ".claude-hub/projects", ".claude-flow/agents", ".codex/sessions", ".codex-work/sessions", ".codexbar/sessions"} {
		if err := os.MkdirAll(filepath.Join(f.home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	claudeSession(t, filepath.Join(f.home, ".claude-hub"), "S-hub", f.repo, "14:05", "14:10")
	claudeSession(t, filepath.Join(f.home, ".claude-hub"), "S-other", filepath.Dir(f.repo), "14:05", "14:10")
	if err := tt.NewCodex("cx-work").Meta(tt.At("14:05"), f.repo, "codex_cli_rs", "").User(tt.At("14:05"), "go").
		Write(tt.CodexPath(filepath.Join(f.home, ".codex-work"), tt.At("14:05"), "cx-work")); err != nil {
		t.Fatal(err)
	}
	claudeSession(t, filepath.Join(f.home, ".claude-flow", "agents"), "S-flow", f.repo, "14:05", "14:10")
	found := f.find(t, f.query())
	for _, id := range []string{"S-hub", "cx-work"} {
		if found[id].Method != model.MatchRootCommit {
			t.Errorf("%s not matched: %+v", id, found)
		}
	}
	for _, id := range []string{"S-flow", "S-other"} {
		if _, ok := found[id]; ok {
			t.Errorf("%s must not match", id)
		}
	}
	f.env["CLAUDE_CONFIG_DIR"] = filepath.Join(f.home, ".claude-hub")
	present := f.scanner.Present(nil)
	if got := f.scanner.Describe(present); got != "~/.claude-hub, ~/.claude, ~/.codex, ~/.codex-work" {
		t.Errorf("roots described as %q", got)
	}
}

func TestCursorMatchedByToken(t *testing.T) {
	f := newFixture(t)
	path := tt.CursorPath(f.home, "work-login", "c1.jsonl")
	if err := tt.NewCursor().Message(tt.At("14:05"), "user", "see TASK.md amt_X1y2Z3").Message(tt.At("14:06"), "assistant", "ok").Write(path); err != nil {
		t.Fatal(err)
	}
	q := f.query()
	trajectory, _, matches, err := f.scanner.Trajectory(context.Background(), q, transcript.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].Method != model.MatchToken {
		t.Fatalf("matches: %+v", matches)
	}
	if !trajectory.Agents[0].Unpriced {
		t.Fatal("cursor agent not unpriced")
	}
}

func TestMultiTaskTranscriptAttribution(t *testing.T) {
	f := newFixture(t)
	second := filepath.Join(filepath.Dir(f.repo), "orders-table")
	secondRoot := tt.NewRepo(t, second, "orders-table")
	sessionDir := filepath.Dir(f.repo)
	claudeRoot := filepath.Join(f.home, ".claude")
	if err := tt.NewClaude("multi", sessionDir).
		User(tt.At("14:05"), "do both").
		ToolResult(tt.At("14:05"), "r1", "orders TASK.md token amt_Orders9", false).
		Assistant(tt.At("14:06"), "m1", "claude-sonnet-5-5", tt.Usage(100, 0, 0, 0, 10, "standard"), tt.Text("plan")).
		Assistant(tt.At("14:07"), "m2", "claude-sonnet-5-5", tt.Usage(10, 0, 0, 0, 1, "standard"),
			tt.ToolUse("w1", "Write", map[string]any{"file_path": filepath.Join(f.repo, "limit.go"), "content": "package limit\n"})).
		Assistant(tt.At("14:08"), "m3", "claude-sonnet-5-5", tt.Usage(20, 0, 0, 0, 2, "standard"),
			tt.ToolUse("w2", "Write", map[string]any{"file_path": filepath.Join(second, "orders.go"), "content": "package orders\n"})).
		WithCwd(f.repo).
		Assistant(tt.At("14:09"), "m4", "claude-sonnet-5-5", tt.Usage(7, 0, 0, 0, 1, "standard"), tt.Text("in repo")).
		Write(tt.ClaudeMainPath(claudeRoot, "-multi", "multi")); err != nil {
		t.Fatal(err)
	}
	q := f.query()
	q.RootCommit = ""
	q.TaskToken = ""
	q.OtherTasks = []discover.TaskRef{{ID: "orders-table", RootCommit: secondRoot, Token: "amt_Orders9", Dir: second}}
	trajectory, report, matches, err := f.scanner.Trajectory(context.Background(), q, transcript.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("matched without evidence: %+v", matches)
	}
	q.RootCommit = f.root
	trajectory, report, matches, err = f.scanner.Trajectory(context.Background(), q, transcript.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || len(matches[0].Tasks) != 2 {
		t.Fatalf("matches: %+v", matches)
	}
	if report.Shared == 0 {
		t.Fatal("no shared events")
	}
	var input int64
	for _, event := range trajectory.Events {
		if event.Tool == "Write" && event.CallID == "w2" {
			t.Fatal("other task's write kept")
		}
		if event.Usage != nil {
			input += event.Usage.Input
		}
	}
	if want := int64(50 + 10 + 7); input != want {
		t.Fatalf("input = %d, want %d", input, want)
	}
}

func (f *fixture) matchCount(t *testing.T, sessionID string) int {
	t.Helper()
	matches, err := f.scanner.Find(context.Background(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, m := range matches {
		if m.SessionID == sessionID {
			count++
		}
	}
	return count
}

func TestSymlinkedProfileCountsASessionOnce(t *testing.T) {
	f := newFixture(t)
	work := filepath.Join(f.home, ".claude-work")
	claudeSession(t, work, "S-link", f.repo, "14:05", "14:10")
	if err := os.Symlink(work, filepath.Join(f.home, ".claude")); err != nil {
		t.Fatal(err)
	}
	f.env["CLAUDE_CONFIG_DIR"] = filepath.Join(f.home, ".claude")
	if got := f.matchCount(t, "S-link"); got != 1 {
		t.Fatalf("S-link matched %d times", got)
	}
	if got := f.scanner.Describe(f.scanner.Present(nil)); got != "~/.claude" {
		t.Fatalf("roots described as %q", got)
	}
}

func TestCopiedProfileCountsASessionOnce(t *testing.T) {
	f := newFixture(t)
	claudeSession(t, filepath.Join(f.home, ".claude"), "S-copy", f.repo, "14:05", "14:20")
	claudeSession(t, filepath.Join(f.home, ".claude-old"), "S-copy", f.repo, "14:05", "14:10")
	matches, err := f.scanner.Find(context.Background(), f.query())
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("matches = %d, want 1", len(matches))
	}
	if !matches[0].Session.LastTS.Equal(tt.At("14:20")) {
		t.Fatalf("kept the shorter copy: %s", matches[0].Path)
	}
}

func TestOneSessionIDInTwoTaskFoldersCountsForEachTask(t *testing.T) {
	f := newFixture(t)
	otherRepo := filepath.Join(filepath.Dir(f.repo), "orders-table")
	otherRoot := tt.NewRepo(t, otherRepo, "orders-table")
	claudeRoot := filepath.Join(f.home, ".claude")
	claudeSession(t, claudeRoot, "S-replay", f.repo, "14:05", "14:20")
	if err := tt.NewClaude("S-replay", otherRepo).
		User(tt.At("14:05"), "work").
		Assistant(tt.At("14:30"), "m-other", "claude-sonnet-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"), tt.Text("ok")).
		Write(tt.ClaudeMainPath(claudeRoot, "-other", "S-replay")); err != nil {
		t.Fatal(err)
	}
	if got := f.matchCount(t, "S-replay"); got != 1 {
		t.Fatalf("login-rate-limit matched S-replay %d times", got)
	}
	other := f.query()
	other.TaskID, other.RootCommit, other.TaskDir, other.TaskToken = "orders-table", otherRoot, otherRepo, "amt_Other1"
	matches, err := f.scanner.Find(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].SessionID != "S-replay" {
		t.Fatalf("orders-table matches = %+v", matches)
	}
}
