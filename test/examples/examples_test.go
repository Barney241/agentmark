package examples

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Barney241/agentmark/taskpack"
)

const (
	repoRoot    = "../.."
	examplesDir = "../../examples/tasks"
	testTimeout = 3 * time.Minute
)

func TestExampleTasksAreValid(t *testing.T) {
	tasks, err := taskpack.LoadPack(context.Background(), examplesDir, taskpack.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) == 0 {
		t.Fatal("no example tasks")
	}
	for _, task := range tasks {
		if !task.Valid() {
			t.Errorf("%s: %v", task.ID(), task.Problems)
		}
	}
}

func TestHiddenTestsFailOnRepoAndPassWithSolution(t *testing.T) {
	tasks, err := taskpack.LoadPack(context.Background(), examplesDir, taskpack.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		t.Run(task.ID(), func(t *testing.T) {
			for _, runner := range task.Definition.Runners {
				if runner.Kind != "go" {
					t.Skipf("runner %q is checked by pack validate", runner.Kind)
				}
			}
			starting := workspace(t, task, false)
			if out, err := goTest(t, starting); err == nil {
				t.Fatalf("hidden tests pass on repo/ without the solution:\n%s", out)
			}
			solved := workspace(t, task, true)
			if out, err := goTest(t, solved); err != nil {
				t.Fatalf("hidden tests fail with solution.patch: %v\n%s", err, out)
			}
		})
	}
}

func TestOnlyExampleTaskFolderIsHelloAPI(t *testing.T) {
	var found []string
	err := filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == taskpack.DefinitionFile {
			rel, _ := filepath.Rel(repoRoot, filepath.Dir(path))
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0] != "examples/tasks/hello-api" {
		t.Fatalf("task folders in the public repo = %v, want only examples/tasks/hello-api", found)
	}
}

func TestImageCopiesOnlyExampleTasks(t *testing.T) {
	dockerfile, err := os.ReadFile(filepath.Join(repoRoot, "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(dockerfile), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || !strings.EqualFold(fields[0], "COPY") || strings.HasPrefix(fields[1], "--from") {
			continue
		}
		sources := fields[1 : len(fields)-1]
		for _, src := range sources {
			allowed := src == "go.mod" || src == "go.sum" || src == "examples/tasks" || src == "."
			if !allowed {
				t.Errorf("Dockerfile copies %q into the image", src)
			}
		}
	}
	ignore, err := os.ReadFile(filepath.Join(repoRoot, ".dockerignore"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"agentmark-tasks", "secrets"} {
		if !bytes.Contains(ignore, []byte(want)) {
			t.Errorf(".dockerignore does not exclude %s", want)
		}
	}
}

func workspace(t *testing.T, task *taskpack.Task, withSolution bool) string {
	t.Helper()
	dir := t.TempDir()
	copyTree(t, filepath.Join(task.Dir, taskpack.RepoDir), dir)
	if withSolution {
		patch, err := filepath.Abs(filepath.Join(task.Dir, taskpack.SolutionFile))
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("git", "apply", "--whitespace=nowarn", patch)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git apply solution.patch: %v\n%s", err, out)
		}
	}
	copyTree(t, filepath.Join(task.Dir, taskpack.HiddenDir), dir)
	return dir
}

func goTest(t *testing.T, dir string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOWORK=off")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}
