package grade_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/taskpack"
)

const dockerTestsEnv = "AGENTMARK_ACCEPTANCE_DOCKER"

func requireDocker(t *testing.T) *grade.Docker {
	t.Helper()
	if os.Getenv(dockerTestsEnv) != "1" {
		t.Skipf("set %s=1 to run sandbox tests", dockerTestsEnv)
	}
	docker, err := grade.NewDocker("unix:///var/run/docker.sock")
	if err != nil {
		t.Fatal(err)
	}
	if err := docker.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	return docker
}

func exampleTask(t *testing.T, docker *grade.Docker) *taskpack.Task {
	t.Helper()
	ctx := context.Background()
	task, err := taskpack.LoadTask(ctx, filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID), taskpack.Options{Images: grade.ImageProvider{Docker: docker}})
	if err != nil {
		t.Fatal(err)
	}
	if !task.Valid() {
		t.Fatalf("example task invalid: %v", task.Problems)
	}
	return task
}

func gradeExample(t *testing.T, diff []byte) grade.Graded {
	t.Helper()
	docker := requireDocker(t)
	task := exampleTask(t, docker)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	origin, err := grade.OriginFromDir(ctx, filepath.Join(task.Dir, taskpack.RepoDir))
	if err != nil {
		t.Fatal(err)
	}
	defer origin.Close()
	graded, err := grade.Grade(ctx, grade.Sandbox{Docker: docker}, grade.Attempt{JobID: "test-" + t.Name(), Task: task, Origin: origin, Diff: diff})
	if err != nil {
		t.Fatal(err)
	}
	return graded
}

func TestSandboxStarterRepoFailsHiddenTests(t *testing.T) {
	graded := gradeExample(t, nil)
	outcome := graded.Outcome
	if outcome.Expected == 0 || outcome.Passed == outcome.Expected {
		t.Fatalf("starter repo outcome %+v, log:\n%s", outcome, graded.Run.LogTail)
	}
}

func TestSandboxSolutionPassesHiddenTests(t *testing.T) {
	diff, err := os.ReadFile(filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID, taskpack.SolutionFile))
	if err != nil {
		t.Fatal(err)
	}
	graded := gradeExample(t, diff)
	if !graded.Outcome.AllPassed() {
		t.Fatalf("solution outcome %+v, log:\n%s", graded.Outcome, graded.Run.LogTail)
	}
	if graded.Run.Elapsed > grade.SolutionTimeLimit(taskpack.DefaultSandboxLimits) {
		t.Fatalf("solution took %s", graded.Run.Elapsed)
	}
}

func chattyFileDiff() []byte {
	lines := []string{"package helloapi", "", "import (", "\t\"fmt\"", "\t\"strings\"", ")", "", "func init() {", "\tfor range 3000 {", "\t\tfmt.Println(strings.Repeat(\"chatty \", 150))", "\t}", "}"}
	hunk := fmt.Sprintf("diff --git a/chatty.go b/chatty.go\nnew file mode 100644\n--- /dev/null\n+++ b/chatty.go\n@@ -0,0 +1,%d @@\n", len(lines))
	for _, line := range lines {
		hunk += "+" + line + "\n"
	}
	return []byte(hunk)
}

func TestSandboxSolutionPrintingBeyondTheCaptureLimitStillPasses(t *testing.T) {
	diff, err := os.ReadFile(filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID, taskpack.SolutionFile))
	if err != nil {
		t.Fatal(err)
	}
	graded := gradeExample(t, append(diff, chattyFileDiff()...))
	if !graded.Outcome.AllPassed() {
		t.Fatalf("chatty solution outcome %+v, log:\n%s", graded.Outcome, graded.Run.LogTail)
	}
	if !strings.Contains(graded.Run.LogTail, "chatty") {
		t.Fatalf("log tail lost the submission output:\n%s", graded.Run.LogTail)
	}
}

func TestSandboxDiffThatDoesNotApplySkipsTheRun(t *testing.T) {
	graded := gradeExample(t, []byte("diff --git a/missing.go b/missing.go\n--- a/missing.go\n+++ b/missing.go\n@@ -1 +1 @@\n-a\n+b\n"))
	if graded.Ran() || graded.Outcome.CorrectnessRatio() != 0 {
		t.Fatalf("expected no run, got %+v", graded.Outcome)
	}
}
