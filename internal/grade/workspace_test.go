package grade_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/taskpack"
)

func buildWorkspace(t *testing.T, diff string) grade.Workspace {
	t.Helper()
	ctx := context.Background()
	origin, err := grade.OriginFromDir(ctx, filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID, taskpack.RepoDir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(origin.Close)
	workspace, err := origin.Build(ctx, grade.WorkspaceRequest{Diff: []byte(diff)})
	if err != nil {
		t.Fatal(err)
	}
	return workspace
}

func TestDiffWithForeignPathPrefixesIsNotApplied(t *testing.T) {
	diff := "diff --git x/server_test.go y/server_test.go\n--- x/server_test.go\n+++ y/server_test.go\n@@ -1,3 +1,4 @@\n package helloapi\n+// touched\n \n import (\n"
	workspace := buildWorkspace(t, diff)
	if workspace.Applied || !strings.Contains(workspace.ApplyError, "headers do not name") {
		t.Fatalf("applied=%v error=%q", workspace.Applied, workspace.ApplyError)
	}
}

func TestDiffAddingASymlinkIsNotApplied(t *testing.T) {
	diff := "diff --git a/link b/link\nnew file mode 120000\n--- /dev/null\n+++ b/link\n@@ -0,0 +1 @@\n+/etc/passwd\n\\ No newline at end of file\n"
	workspace := buildWorkspace(t, diff)
	if workspace.Applied || !strings.Contains(workspace.ApplyError, "symlink") {
		t.Fatalf("applied=%v error=%q", workspace.Applied, workspace.ApplyError)
	}
}

func TestPlainDiffStillApplies(t *testing.T) {
	diff := "diff --git a/notes.txt b/notes.txt\nnew file mode 100644\n--- /dev/null\n+++ b/notes.txt\n@@ -0,0 +1 @@\n+hello\n"
	if workspace := buildWorkspace(t, diff); !workspace.Applied {
		t.Fatalf("plain diff rejected: %s", workspace.ApplyError)
	}
}
