package packtest_test

import (
	"os/exec"
	"slices"
	"testing"

	"github.com/Barney241/agentmark/internal/packtest"
)

func TestTaskFoldersHandlesUnusualPaths(t *testing.T) {
	for _, withGit := range []bool{true, false} {
		root := t.TempDir()
		packtest.Write(t, root, "examples/tasks/hello-api/task.toml", "")
		packtest.Write(t, root, "examples/tasks/café/task.toml", "")
		packtest.Write(t, root, "a b/task.toml", "")
		packtest.Write(t, root, "ignored/task.toml", "")
		packtest.Write(t, root, ".gitignore", "ignored/\n")
		want := []string{"a b", "examples/tasks/café", "examples/tasks/hello-api", "ignored"}
		if withGit {
			if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
				t.Fatalf("git init: %v %s", err, out)
			}
			want = []string{"a b", "examples/tasks/café", "examples/tasks/hello-api"}
		}
		got, err := packtest.TaskFolders(root)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("git=%v: folders = %q, want %q", withGit, got, want)
		}
	}
}
