package tasks_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/tasks/internal/registry"
	"github.com/Barney241/agentmark/tasks/internal/scoring"
)

func discoverTasks(t *testing.T) []registry.Task {
	t.Helper()
	found, err := registry.Discover(".")
	if err != nil {
		t.Fatalf("discover tasks: %v", err)
	}
	if len(found) == 0 {
		t.Fatal("no tasks found")
	}
	return found
}

func validationMode(t *testing.T) registry.Mode {
	switch os.Getenv("AGENTMARK_VALIDATE_MODE") {
	case "docker":
		return registry.DockerMode
	case "host":
		return registry.HostMode
	}
	if registry.DockerAvailable() {
		return registry.DockerMode
	}
	return registry.HostMode
}

func TestTaskRegistry(t *testing.T) {
	mode := validationMode(t)
	t.Logf("validation mode: %s", mode)
	for _, task := range discoverTasks(t) {
		t.Run(task.ID, func(t *testing.T) {
			t.Parallel()
			if mode == registry.DockerMode {
				if err := task.EnsureImage(); err != nil {
					t.Fatal(err)
				}
			}
			t.Run("manifest", func(t *testing.T) { checkManifest(t, task) })
			t.Run("brief", func(t *testing.T) { checkBrief(t, task) })
			t.Run("canary", func(t *testing.T) { checkCanary(t, task) })
			t.Run("calibration", func(t *testing.T) { checkCalibration(t, task) })
			t.Run("solution-leaves-protected-paths", func(t *testing.T) { checkProtected(t, task) })
			t.Run("starting-state-fails-hidden-tests", func(t *testing.T) { checkStartingState(t, task, mode) })
			t.Run("reference-solution-passes", func(t *testing.T) { checkReference(t, task, mode) })
		})
	}
}

func checkManifest(t *testing.T, task registry.Task) {
	if err := task.Validate(); err != nil {
		t.Fatal(err)
	}
}

func checkBrief(t *testing.T, task registry.Task) {
	hints, err := task.BriefHints()
	if err != nil {
		t.Fatal(err)
	}
	if len(hints) > 0 {
		t.Fatalf("brief.md contains implementation hints: %s", strings.Join(hints, ", "))
	}
}

func checkCanary(t *testing.T, task registry.Task) {
	canary, err := task.Canary()
	if err != nil {
		t.Fatal(err)
	}
	if canary == nil {
		t.Skip("no canary.toml")
	}
	if err := task.ValidateCanary(canary); err != nil {
		t.Fatal(err)
	}
}

func checkCalibration(t *testing.T, task registry.Task) {
	raw, err := os.ReadFile(task.CalibrationPath())
	if err != nil {
		t.Fatal(err)
	}
	record, err := registry.DecodeCalibration(raw)
	if err != nil {
		t.Fatalf("trials/calibration.json does not match the canonical shape: %v", err)
	}
	if err := record.Check(task); err != nil {
		t.Fatal(err)
	}
	hash, err := registry.ContentHash(task.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if record.ContentHash != hash {
		t.Fatalf("content_hash %s is stale, the task now hashes to %s; recalibrate or run calibrate -summarize after a change that agents never see", record.ContentHash, hash)
	}
}

func checkProtected(t *testing.T, task registry.Task) {
	patched, err := registry.PatchedFiles(task.Path("solution.patch"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range patched {
		if slices.Contains(task.ProtectedPaths, file) {
			t.Errorf("solution.patch modifies protected path %s", file)
		}
	}
}

func checkStartingState(t *testing.T, task registry.Task, mode registry.Mode) {
	workspace := prepare(t, task, registry.Starting)
	if output, err := task.RunSuites(mode, workspace); err == nil {
		t.Fatalf("test suites passed on the starting state with hidden tests overlaid\n%s", tail(output))
	}
	score := scoreHidden(t, task, mode, workspace)
	if score.Passed == score.Total {
		t.Fatalf("all %d hidden tests passed on the starting state", score.Total)
	}
	if score.Passed == 0 {
		t.Fatalf("no hidden test passed on the starting state; cover must-stay-working behavior too")
	}
	if score.Missing > 0 {
		t.Fatalf("%d hidden tests did not report a result on the starting state (build or load failure)", score.Missing)
	}
	t.Logf("starting state: %d/%d hidden tests pass, failing: %s", score.Passed, score.Total, strings.Join(score.Failed(), ", "))
}

func checkReference(t *testing.T, task registry.Task, mode registry.Mode) {
	workspace := prepare(t, task, registry.Reference)
	if output, err := task.RunSuites(mode, workspace); err != nil {
		t.Fatalf("test suites failed on the reference solution: %v\n%s", err, tail(output))
	}
	score := scoreHidden(t, task, mode, workspace)
	if score.Total == 0 || score.Passed != score.Total {
		t.Fatalf("reference solution passes %d/%d hidden tests, failing: %s", score.Passed, score.Total, strings.Join(score.Failed(), ", "))
	}
	t.Logf("reference solution: %d/%d hidden tests pass", score.Passed, score.Total)
}

func prepare(t *testing.T, task registry.Task, variant registry.Variant) string {
	t.Helper()
	workspace := t.TempDir()
	if err := task.Prepare(workspace, variant); err != nil {
		t.Fatal(err)
	}
	return workspace
}

func scoreHidden(t *testing.T, task registry.Task, mode registry.Mode, workspace string) scoring.Score {
	t.Helper()
	score, err := task.ScoreHidden(mode, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if score.Total == 0 {
		t.Fatal("no hidden tests found")
	}
	return score
}

func tail(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	return strings.Join(lines, "\n")
}
