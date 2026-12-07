package client

import "testing"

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
