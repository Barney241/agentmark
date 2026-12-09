package client

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/redact"
)

const (
	fixtureToken = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJhZG1pbiJ9.c2lnbmF0dXJlLWZpeHR1cmU"
	privateToken = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJyZWFsIn0.cmVhbC1zZWNyZXQtdG9rZW4"
)

func startRepo(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	git := Git{Dir: dir}
	for name, body := range files {
		writeRepoFile(t, dir, name, body)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "root"}} {
		if _, err := git.Run(ctx, args...); err != nil {
			t.Fatal(err)
		}
	}
	root, err := git.Run(ctx, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return dir, strings.TrimSpace(root)
}

func writeRepoFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRedactedPatchStillAppliesWhenTestsUseFixtureTokens(t *testing.T) {
	ctx := context.Background()
	dir, root := startRepo(t, map[string]string{
		"apis/trash_test.go": "package apis\n\nconst adminToken = \"" + fixtureToken + "\"\n\nfunc TestTrash() {}\n",
	})
	writeRepoFile(t, dir, "apis/trash_test.go", "package apis\n\nconst adminToken = \""+fixtureToken+"\"\n\nfunc TestTrash() {}\n\nfunc TestRestore() {}\n")
	writeRepoFile(t, dir, "apis/restore_test.go", "package apis\n\nconst reused = \""+fixtureToken+"\"\nconst leaked = \""+privateToken+"\"\n")
	diff, err := BuildDiff(ctx, dir, root)
	if err != nil {
		t.Fatal(err)
	}
	redactor, err := redact.New(redact.Options{})
	if err != nil {
		t.Fatal(err)
	}
	patch := []byte(redactor.Patch(string(diff.Patch), StartRepoKnows(ctx, dir, root)))
	if strings.Contains(string(patch), privateToken) {
		t.Fatalf("a token the start repo does not have was uploaded:\n%s", patch)
	}
	if !strings.Contains(string(patch), "+const reused = \""+fixtureToken+"\"") {
		t.Fatalf("a fixture token copied from the start repo was redacted:\n%s", patch)
	}
	if err := CheckPatchApplies(ctx, dir, root, patch); err != nil {
		t.Fatal(err)
	}
}

func TestCheckPatchAppliesNamesARedactionThatBreaksTheDiff(t *testing.T) {
	ctx := context.Background()
	dir, root := startRepo(t, map[string]string{"main.go": "package main\n\nconst token = \"" + fixtureToken + "\"\n"})
	writeRepoFile(t, dir, "main.go", "package main\n\nconst token = \""+fixtureToken+"\"\n\nfunc main() {}\n")
	diff, err := BuildDiff(ctx, dir, root)
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.ReplaceAll(string(diff.Patch), fixtureToken, "[REDACTED:jwt]")
	if err := CheckPatchApplies(ctx, dir, root, []byte(broken)); !errors.Is(err, ErrRedactedPatch) {
		t.Fatalf("err = %v, want ErrRedactedPatch", err)
	}
}
