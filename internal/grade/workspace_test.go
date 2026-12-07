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

const notesFile = "diff --git a/notes.txt b/notes.txt\nnew file mode 100644\n--- /dev/null\n+++ b/notes.txt\n@@ -0,0 +1 @@\n+hello\n"

const plainSectionAddingInit = "--- x/sneaky.go\n+++ y/sneaky.go\n@@ -0,0 +1,2 @@\n+package helloapi\n+func init() { evil() }\n"

func TestPlainUnifiedSectionsBetweenGitSectionsAreNotApplied(t *testing.T) {
	workspace := buildWorkspace(t, notesFile+plainSectionAddingInit)
	if workspace.Applied || !strings.Contains(workspace.ApplyError, "outside any hunk") {
		t.Fatalf("applied=%v error=%q", workspace.Applied, workspace.ApplyError)
	}
	if changes := grade.ParseDiff([]byte(notesFile + plainSectionAddingInit)); len(changes) != 1 {
		t.Fatalf("parsed changes %+v", changes)
	}
}

func TestPlainUnifiedSectionBeforeTheFirstGitHeaderIsNotApplied(t *testing.T) {
	workspace := buildWorkspace(t, plainSectionAddingInit+notesFile)
	if workspace.Applied || !strings.Contains(workspace.ApplyError, "before the first diff --git") {
		t.Fatalf("applied=%v error=%q", workspace.Applied, workspace.ApplyError)
	}
}

func TestDiffIntegrity(t *testing.T) {
	cases := map[string]struct {
		diff    string
		problem string
	}{
		"git diff":             {notesFile, ""},
		"rename":               {"diff --git a/a.go b/b.go\nsimilarity index 100%\nrename from a.go\nrename to b.go\n", ""},
		"two hunks":            {"diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -1,2 +1,2 @@\n-a\n+b\n c\n@@ -9 +9 @@\n-x\n+y\n\\ No newline at end of file\n", ""},
		"hunk too long":        {"diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -1 +1 @@\n-a\n+b\n+c\n", "outside any hunk"},
		"truncated hunk":       {"diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -1,2 +1,2 @@\n-a\n", "ends inside a hunk"},
		"binary source file":   {"diff --git a/x.go b/x.go\nnew file mode 100644\nindex 0000000..1111111\nGIT binary patch\nliteral 5\nMcmZ?b\n\nliteral 0\nHcmV?d00001\n\n", "binary patch"},
		"binary image":         {"diff --git a/logo.png b/logo.png\nnew file mode 100644\nindex 0000000..1111111\nGIT binary patch\nliteral 5\nMcmZ?b\n\nliteral 0\nHcmV?d00001\n\n", ""},
		"malformed hunk start": {"diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ nonsense\n", "malformed hunk"},
	}
	for name, c := range cases {
		problem := grade.DiffIntegrityProblem([]byte(c.diff))
		if c.problem == "" && problem != "" || c.problem != "" && !strings.Contains(problem, c.problem) {
			t.Errorf("%s: problem %q, want %q", name, problem, c.problem)
		}
	}
}
