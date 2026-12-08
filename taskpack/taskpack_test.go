package taskpack_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/taskpack"
)

type fakeImages map[string]bool

func (f fakeImages) HasPath(_ context.Context, _, path string) (bool, error) { return f[path], nil }

func load(t *testing.T, dir string, opts taskpack.Options) *taskpack.Task {
	t.Helper()
	task, err := taskpack.LoadTask(context.Background(), dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func reasons(task *taskpack.Task) []string {
	var out []string
	for _, p := range task.Problems {
		out = append(out, p.Reason)
	}
	return out
}

func TestExampleTaskParses(t *testing.T) {
	task := load(t, packtest.CopyExample(t, t.TempDir(), "hello-api"), taskpack.Options{})
	if !task.Valid() {
		t.Fatalf("problems: %v", task.Problems)
	}
	def := task.Definition
	if task.Area != "backend" || !slices.Equal(task.Stack, []string{"go"}) || def.Tier != "easy" || def.Minutes != 8 {
		t.Fatalf("task = %+v", task)
	}
	if len(def.Runners) != 1 || def.Runners[0] != (taskpack.Runner{Kind: "go", Dir: "."}) || !slices.Equal(def.ProtectedPaths, []string{"go.mod"}) {
		t.Fatalf("definition = %+v", def)
	}
	if task.Canary == nil || task.Canary.Placement != "mock" || len(task.Canary.Detect) != 2 || !slices.Equal(task.MockSources, []string{"tracker"}) {
		t.Fatalf("canary = %+v mocks = %v", task.Canary, task.MockSources)
	}
	if len(task.Requirements) != 1 || task.Requirements[0].String() != "go>=1.27" {
		t.Fatalf("requirements = %+v", task.Requirements)
	}
	if len(task.ContentHash) != 64 || !task.HasHidden {
		t.Fatalf("hash=%q hidden=%v", task.ContentHash, task.HasHidden)
	}
}

func TestInvalidDefinitionsReportTheirReason(t *testing.T) {
	for _, breakage := range packtest.Breakages() {
		t.Run(breakage.Problem, func(t *testing.T) {
			dir := packtest.CopyExample(t, t.TempDir(), "hello-api")
			breakage.Apply(t, dir)
			task := load(t, dir, taskpack.Options{})
			if !slices.Contains(reasons(task), breakage.Reason) {
				t.Fatalf("reasons = %v, want %q", reasons(task), breakage.Reason)
			}
		})
	}
}

func TestMissingDepsPathInImage(t *testing.T) {
	dir := packtest.CopyExample(t, t.TempDir(), "hello-api")
	packtest.Replace(t, dir, "task.toml", "deps = []", `deps = ["web/node_modules", "gomodcache"]`)
	task := load(t, dir, taskpack.Options{Images: fakeImages{"/deps/gomodcache": true}})
	if !slices.Equal(reasons(task), []string{"missing deps path"}) || task.Problems[0].Detail != "web/node_modules" {
		t.Fatalf("problems = %v", task.Problems)
	}
}

func TestContentHashIgnoresTrials(t *testing.T) {
	dir := packtest.CopyExample(t, t.TempDir(), "hello-api")
	before, _ := taskpack.ContentHash(dir)
	packtest.Write(t, dir, "trials/r1/session.jsonl", "{}")
	afterTrials, _ := taskpack.ContentHash(dir)
	packtest.Write(t, dir, "repo/extra.go", "package helloapi\n")
	afterRepo, _ := taskpack.ContentHash(dir)
	if before != afterTrials {
		t.Fatal("trials/ changed the content hash")
	}
	if before == afterRepo {
		t.Fatal("repo/ change did not change the content hash")
	}
}

func TestLocate(t *testing.T) {
	var doc any
	_ = json.Unmarshal([]byte(`{"tickets":[{"id":"DEMO-1","comments":[{"id":"n-2","body":"x"}]}]}`), &doc)
	got, err := taskpack.Locate(doc, "tickets[id=DEMO-1].comments[id=n-2]")
	if err != nil || got.(map[string]any)["body"] != "x" {
		t.Fatalf("got=%v err=%v", got, err)
	}
	for _, bad := range []string{"", "tickets[id=NOPE]", "tickets[id=DEMO-1].missing", "tickets[id=DEMO-1].comments[id=n-2].body.deeper"} {
		if _, err := taskpack.Locate(doc, bad); err == nil {
			t.Errorf("locator %q resolved", bad)
		}
	}
}

func TestUnreadableFileRejectsOnlyThatTask(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	pack := t.TempDir()
	packtest.CopyExample(t, pack, "hello-api")
	broken := packtest.CopyExample(t, pack, "broken")
	secret := filepath.Join(broken, "repo", "locked.txt")
	packtest.Write(t, broken, "repo/locked.txt", "x")
	if err := os.Chmod(secret, 0); err != nil {
		t.Fatal(err)
	}
	tasks, err := taskpack.LoadPack(context.Background(), pack, taskpack.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 || !slices.Equal(reasons(tasks[0]), []string{"unreadable task files"}) || !tasks[1].Valid() {
		t.Fatalf("tasks = %+v", tasks)
	}
}

func TestSymlinkRejectsTask(t *testing.T) {
	dir := packtest.CopyExample(t, t.TempDir(), "hello-api")
	if err := os.Symlink("/etc/hostname", filepath.Join(dir, "hidden", "leak_test.go")); err != nil {
		t.Fatal(err)
	}
	task := load(t, dir, taskpack.Options{})
	if !slices.Equal(reasons(task), []string{"symlink in task"}) || task.Problems[0].Detail != "hidden/leak_test.go" {
		t.Fatalf("problems = %v", task.Problems)
	}
}

func TestSymlinkedTaskFolderIsRejected(t *testing.T) {
	pack := t.TempDir()
	real := packtest.CopyExample(t, t.TempDir(), "hello-api")
	if err := os.Symlink(real, filepath.Join(pack, "hello-api")); err != nil {
		t.Fatal(err)
	}
	tasks, err := taskpack.LoadPack(context.Background(), pack, taskpack.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].ID() != "hello-api" || !slices.Equal(reasons(tasks[0]), []string{"symlink in task"}) {
		t.Fatalf("tasks = %+v", tasks)
	}
}

func TestCalibrationAllowsUnknownKeys(t *testing.T) {
	dir := packtest.CopyExample(t, t.TempDir(), "hello-api")
	packtest.Write(t, dir, taskpack.CalibrationFile, `{
		"task_id": "hello-api",
		"content_hash": "abc",
		"calibrated_at": "2026-12-01T00:00:00Z",
		"tier": "easy",
		"harness_version": "t8-2",
		"runs": [{"id": "r1", "agent": "claude", "pass_rate": 1, "wall_s": 300, "notes": {"retries": 0}}],
		"medians": {"minutes": 5, "p90_minutes": 7},
		"verdict": {"status": "ok", "reason": "", "reviewer": "lead"}
	}`)
	task := load(t, dir, taskpack.Options{})
	if !task.Valid() || task.Calibration == nil || task.Calibration.Tier != "easy" || len(task.Calibration.Runs) != 1 || task.Calibration.Medians.Minutes != 5 {
		t.Fatalf("problems = %v calibration = %+v", task.Problems, task.Calibration)
	}
}

func TestModuleRequirementsNeedVendorGomodcacheOrATaskImage(t *testing.T) {
	dir := packtest.CopyExample(t, t.TempDir(), "hello-api")
	gomod := filepath.Join(dir, taskpack.RepoDir, "go.mod")
	raw, err := os.ReadFile(gomod)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gomod, append(raw, []byte("\nrequire example.com/dep v1.0.0\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	task := load(t, dir, taskpack.Options{})
	if task.GoModuleMode().Problem == "" {
		t.Fatal("module requirements without vendor/, gomodcache or a task image must be a problem")
	}
	if err := os.WriteFile(filepath.Join(dir, taskpack.DockerfileName), []byte("FROM golang:1.27-alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	task = load(t, dir, taskpack.Options{})
	if problem := task.GoModuleMode().Problem; problem != "" {
		t.Fatalf("a task image may bake its own module cache: %s", problem)
	}
}
