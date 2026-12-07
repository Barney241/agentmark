package model

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const addedLineHashBytes = 8

func AddedLineHash(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", false
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:addedLineHashBytes]), true
}

var DiffExclusions = []string{
	"TASK.md",
	".agentmark/**",
	".mcp.json",
	".cursor/**",
	".claude/**",
	".codex/**",
	"CLAUDE.md",
	"AGENTS.md",
	"GEMINI.md",
	".cursorrules",
	".windsurfrules",
	".github/copilot-instructions.md",
	".vscode/**",
	".idea/**",
	"**/.DS_Store",
}
