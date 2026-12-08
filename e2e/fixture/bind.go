package fixture

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/grade"
)

const (
	TaskDirPlaceholder   = grade.TaskDirPlaceholder
	TaskTokenPlaceholder = grade.TaskTokenPlaceholder
	ServerURLPlaceholder = "{{SERVER_URL}}"
	MCPTokenPlaceholder  = "{{MCP_TOKEN}}"
	ClaudeDirPlaceholder = "{{CLAUDE_CONFIG_DIR}}"
	HomePlaceholder      = "{{HOME}}"
	taskSlug             = "task"
	taskRootSlug         = "task-root"
	liveTimeLayout       = "2006-01-02T15:04:05.000Z"
)

var offsetTimestamp = regexp.MustCompile(`19(?:70-01-0\d|69-12-3[01])T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z`)

type Live struct {
	TaskDir         string
	TaskToken       string
	ServerURL       string
	MCPToken        string
	StartedAt       time.Time
	ClaudeConfigDir string
	CodexHome       string
	Home            string
}

func (l Live) Substitute(text string) string {
	text = strings.NewReplacer(
		TaskDirPlaceholder, l.TaskDir,
		TaskTokenPlaceholder, l.TaskToken,
		ServerURLPlaceholder, l.ServerURL,
		MCPTokenPlaceholder, l.MCPToken,
		ClaudeDirPlaceholder, l.ClaudeConfigDir,
		HomePlaceholder, l.Home,
	).Replace(text)
	return offsetTimestamp.ReplaceAllStringFunc(text, func(match string) string {
		offset, err := time.Parse(time.RFC3339Nano, match)
		if err != nil {
			return match
		}
		return l.StartedAt.Add(offset.Sub(time.Unix(0, 0))).UTC().Format(liveTimeLayout)
	})
}

func ProjectSlug(path string) string {
	return strings.NewReplacer("/", "-", ".", "-").Replace(path)
}

func (l Live) target(file TranscriptFile) (string, error) {
	switch file.Provider {
	case ProviderClaude:
		if l.ClaudeConfigDir == "" {
			return "", fmt.Errorf("%s needs a CLAUDE_CONFIG_DIR", file.Path)
		}
		parts := strings.Split(file.Rel, "/")
		if len(parts) >= 3 && parts[0] == "projects" {
			switch parts[1] {
			case taskSlug:
				parts[1] = ProjectSlug(l.TaskDir)
			case taskRootSlug:
				parts[1] = ProjectSlug(filepath.Dir(l.TaskDir))
			}
		}
		return filepath.Join(l.ClaudeConfigDir, filepath.FromSlash(strings.Join(parts, "/"))), nil
	case ProviderCodex:
		if l.CodexHome == "" {
			return "", fmt.Errorf("%s needs a CODEX_HOME", file.Path)
		}
		day := l.StartedAt.UTC().Format("2006/01/02")
		return filepath.Join(l.CodexHome, "sessions", filepath.FromSlash(day), filepath.Base(file.Rel)), nil
	}
	return "", fmt.Errorf("%s: unknown provider %q", file.Path, file.Provider)
}

func (f *Fixture) Bind(live Live) ([]string, error) {
	files, err := f.Transcripts()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	placed := make([]string, 0, len(files))
	for _, file := range files {
		target, err := live.target(file)
		if err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(file.Path)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, []byte(live.Substitute(string(raw))), 0o600); err != nil {
			return nil, err
		}
		if err := os.Chtimes(target, now, now); err != nil {
			return nil, err
		}
		placed = append(placed, target)
	}
	return placed, nil
}

func (f *Fixture) BoundDiff(live Live) ([]byte, error) {
	raw, err := f.Diff()
	if err != nil {
		return nil, err
	}
	return []byte(strings.NewReplacer(TaskDirPlaceholder, live.TaskDir, TaskTokenPlaceholder, live.TaskToken).Replace(string(raw))), nil
}
