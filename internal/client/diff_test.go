package client

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassifySeparatesAgentConfigAndEditorNoise(t *testing.T) {
	cases := map[string]pathKind{
		"internal/auth/limit.go":          inScope,
		"README.md":                       inScope,
		"docs/CLAUDE.md.bak":              inScope,
		"claude/notes.md":                 inScope,
		TaskFile:                          ignoredConfig,
		MetaDir + "/state.json":           ignoredConfig,
		".DS_Store":                       ignoredConfig,
		"web/.DS_Store":                   ignoredConfig,
		".vscode/settings.json":           ignoredConfig,
		".idea/workspace.xml":             ignoredConfig,
		"CLAUDE.md":                       agentConfig,
		"services/api/AGENTS.md":          agentConfig,
		".mcp.json":                       agentConfig,
		".claude/settings.json":           agentConfig,
		".cursor/rules/go.mdc":            agentConfig,
		".codex/config.toml":              agentConfig,
		".github/copilot-instructions.md": agentConfig,
	}
	for path, want := range cases {
		if got := classify(path); got != want {
			t.Errorf("classify(%q) = %d, want %d", path, got, want)
		}
	}
}

func TestParseNumstatReadsBinaryAndRegularEntries(t *testing.T) {
	changes := parseNumstat("3\t1\tserver.go\x00-\t-\tlogo.png\x00")
	if len(changes) != 2 {
		t.Fatalf("changes %+v", changes)
	}
	if changes[0] != (FileChange{Path: "server.go", Added: 3, Removed: 1}) {
		t.Errorf("text change %+v", changes[0])
	}
	if changes[1].Path != "logo.png" || changes[1].Note != NoteBinary {
		t.Errorf("binary change %+v", changes[1])
	}
}

func TestBuildDiffIgnoresUserPrefixSettings(t *testing.T) {
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[diff]\n\tnoprefix = true\n\tmnemonicPrefix = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	ctx := context.Background()
	git := Git{Dir: dir}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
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
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diff, err := BuildDiff(ctx, dir, strings.TrimSpace(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"diff --git a/main.go b/main.go", "--- a/main.go", "+++ b/main.go"} {
		if !strings.Contains(string(diff.Patch), want) {
			t.Fatalf("patch lacks %q:\n%s", want, diff.Patch)
		}
	}
}
