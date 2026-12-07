package transcript

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/model"
)

const ParserVersion = "0.1.0"

const (
	ProviderClaude = "claude"
	ProviderCodex  = "codex"
	ProviderCursor = "cursor"

	HarnessClaudeCode = "claude-code"
	HarnessCodex      = "codex"
	HarnessCursor     = "cursor"
	HarnessUnknown    = "unknown"
)

const maxLineBytes = 64 << 20

type Session struct {
	Path           string
	Provider       string
	Harness        string
	SessionID      string
	AgentID        string
	ParentSession  string
	Subagent       bool
	SpawnToolUseID string
	Originator     string
	Cwds           []string
	Models         []string
	Effort         string
	FirstTS        time.Time
	LastTS         time.Time
	Events         []Event
	Unreadable     int
	HasUsage       bool
	SHA256         string
	raw            []byte
}

type Event struct {
	Kind    model.EventKind
	TS      time.Time
	Text    string
	Model   string
	Usage   *model.Usage
	Tool    string
	CallID  string
	Input   any
	IsError *bool
	Child   string
	Cwd     string
	Group   string
	Paths   []string
}

func (s *Session) Contains(needle string) bool {
	return needle != "" && bytes.Contains(s.raw, []byte(needle))
}

func (s *Session) Overlaps(start, end time.Time) bool {
	if s.FirstTS.IsZero() || s.LastTS.IsZero() {
		return false
	}
	return !s.LastTS.Before(start) && !s.FirstTS.After(end)
}

func (s *Session) addCwd(cwd string) {
	if cwd != "" && !slices.Contains(s.Cwds, cwd) {
		s.Cwds = append(s.Cwds, cwd)
	}
}

func (s *Session) addModel(modelID string) {
	if modelID != "" && !slices.Contains(s.Models, modelID) {
		s.Models = append(s.Models, modelID)
	}
}

func (s *Session) noteEffort(effort string) {
	if effortRank(effort) > effortRank(s.Effort) {
		s.Effort = effort
	}
}

func effortRank(effort string) int {
	return slices.Index([]string{"", "minimal", "low", "medium", "default", "high", "xhigh", "max"}, strings.ToLower(effort))
}

func (s *Session) touch(ts time.Time) {
	if ts.IsZero() {
		return
	}
	if s.FirstTS.IsZero() || ts.Before(s.FirstTS) {
		s.FirstTS = ts
	}
	if ts.After(s.LastTS) {
		s.LastTS = ts
	}
}

func (s *Session) emit(event Event) {
	s.touch(event.TS)
	if event.Usage != nil {
		s.HasUsage = true
		s.addModel(event.Model)
	}
	s.Events = append(s.Events, event)
}

func ParseFile(path string) (*Session, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	provider := DetectProvider(path, raw)
	session, err := Parse(provider, path, raw)
	if err != nil {
		return nil, err
	}
	if provider == ProviderCursor && session.FirstTS.IsZero() {
		if info, statErr := os.Stat(path); statErr == nil {
			session.touch(info.ModTime())
		}
	}
	return session, nil
}

func Parse(provider, path string, raw []byte) (*Session, error) {
	sum := sha256.Sum256(raw)
	session := &Session{Path: path, Provider: provider, SHA256: hex.EncodeToString(sum[:]), raw: raw}
	switch provider {
	case ProviderClaude:
		session.Harness = HarnessClaudeCode
		parseClaude(session, raw)
	case ProviderCodex:
		session.Harness = HarnessCodex
		parseCodex(session, raw)
	case ProviderCursor:
		session.Harness = HarnessCursor
		parseCursor(session, raw)
	default:
		return nil, fmt.Errorf("unknown transcript provider for %s", path)
	}
	return session, nil
}

func DetectProvider(path string, raw []byte) string {
	slashed := filepath.ToSlash(path)
	if strings.Contains(slashed, "/agent-transcripts/") {
		return ProviderCursor
	}
	if strings.HasPrefix(filepath.Base(path), "rollout-") {
		return ProviderCodex
	}
	scanned := 0
	provider := ""
	forEachLine(raw, func(line []byte) bool {
		scanned++
		var probe struct {
			Type      string          `json:"type"`
			SessionID string          `json:"sessionId"`
			Payload   json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(line, &probe) != nil {
			return scanned < 20
		}
		switch {
		case probe.Type == "session_meta" || len(probe.Payload) > 0:
			provider = ProviderCodex
		case probe.SessionID != "":
			provider = ProviderClaude
		}
		return provider == "" && scanned < 20
	})
	if provider == "" {
		return ProviderCursor
	}
	return provider
}

func forEachLine(raw []byte, visit func([]byte) bool) {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 1<<20), maxLineBytes)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		if !visit(line) {
			return
		}
	}
}

func parseTime(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z07:00", "2006-01-02 15:04:05"} {
		if ts, err := time.Parse(layout, value); err == nil {
			return ts.UTC()
		}
	}
	return time.Time{}
}

func boolPtr(value bool) *bool { return &value }
