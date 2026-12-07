package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/model"
)

type claudeLine struct {
	Type             string          `json:"type"`
	Subtype          string          `json:"subtype"`
	SessionID        string          `json:"sessionId"`
	AgentID          string          `json:"agentId"`
	IsSidechain      bool            `json:"isSidechain"`
	IsMeta           bool            `json:"isMeta"`
	IsCompactSummary bool            `json:"isCompactSummary"`
	Cwd              string          `json:"cwd"`
	Timestamp        string          `json:"timestamp"`
	Effort           json.RawMessage `json:"effort"`
	Speed            string          `json:"speed"`
	Message          *claudeMessage  `json:"message"`
}

type claudeMessage struct {
	ID      string          `json:"id"`
	Model   string          `json:"model"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
	Usage   *claudeUsage    `json:"usage"`
}

type claudeUsage struct {
	InputTokens              int64  `json:"input_tokens"`
	CacheCreationInputTokens int64  `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64  `json:"cache_read_input_tokens"`
	OutputTokens             int64  `json:"output_tokens"`
	Speed                    string `json:"speed"`
	ServiceTier              string `json:"service_tier"`
	OutputTokensDetails      *struct {
		ThinkingTokens int64 `json:"thinking_tokens"`
	} `json:"output_tokens_details"`
	CacheCreation *struct {
		Ephemeral5m int64 `json:"ephemeral_5m_input_tokens"`
		Ephemeral1h int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type claudeSubagentMeta struct {
	ToolUseID string `json:"toolUseId"`
	Model     string `json:"model"`
	Effort    string `json:"effort"`
	AgentType string `json:"agentType"`
}

const syntheticModel = "<synthetic>"

type claudeParser struct {
	session        *Session
	messageEvents  map[string]int
	seenToolUses   map[string]bool
	toolCallGroups map[string]string
}

func parseClaude(session *Session, raw []byte) {
	parser := &claudeParser{
		session:        session,
		messageEvents:  map[string]int{},
		seenToolUses:   map[string]bool{},
		toolCallGroups: map[string]string{},
	}
	if strings.Contains(filepath.ToSlash(session.Path), "/subagents/") {
		session.Subagent = true
		parser.readSubagentMeta()
	}
	forEachLine(raw, func(line []byte) bool {
		var entry claudeLine
		if err := json.Unmarshal(line, &entry); err != nil {
			session.Unreadable++
			return true
		}
		parser.line(entry)
		return true
	})
	if session.Subagent && session.ParentSession == "" {
		session.ParentSession = session.SessionID
	}
}

func (p *claudeParser) readSubagentMeta() {
	raw, err := os.ReadFile(strings.TrimSuffix(p.session.Path, ".jsonl") + ".meta.json")
	if err != nil {
		return
	}
	var meta claudeSubagentMeta
	if json.Unmarshal(raw, &meta) != nil {
		return
	}
	p.session.SpawnToolUseID = meta.ToolUseID
	p.session.noteEffort(meta.Effort)
}

func (p *claudeParser) line(entry claudeLine) {
	s := p.session
	if entry.SessionID != "" && s.SessionID == "" {
		s.SessionID = entry.SessionID
	}
	if entry.AgentID != "" && s.AgentID == "" {
		s.AgentID = entry.AgentID
	}
	if entry.IsSidechain {
		s.Subagent = true
	}
	switch entry.Type {
	case "assistant", "user":
		s.addCwd(entry.Cwd)
	}
	ts := parseTime(entry.Timestamp)
	switch {
	case entry.Type == "system" && entry.Subtype == "compact_boundary":
		s.emit(Event{Kind: model.EventCompaction, TS: ts, Cwd: entry.Cwd})
	case entry.Type == "assistant" && entry.Message != nil:
		p.assistant(entry, ts)
	case entry.Type == "user" && entry.Message != nil:
		p.user(entry, ts)
	}
}

func (p *claudeParser) assistant(entry claudeLine, ts time.Time) {
	s := p.session
	var effort string
	if json.Unmarshal(entry.Effort, &effort) == nil {
		s.noteEffort(effort)
	}
	message := entry.Message
	group := message.ID
	if group == "" {
		group = entry.Timestamp
	}
	blocks := decodeBlocks(message.Content)
	index, seen := p.messageEvents[group]
	if !seen {
		event := Event{Kind: model.EventAssistant, TS: ts, Cwd: entry.Cwd, Group: group}
		if message.Model != syntheticModel {
			event.Model = message.Model
		}
		index = len(s.Events)
		p.messageEvents[group] = index
		s.emit(event)
	}
	if message.Usage != nil && message.Model != syntheticModel {
		usage := message.Usage.normalize(entry.Speed)
		s.Events[index].Usage = &usage
		s.Events[index].Model = message.Model
		s.HasUsage = true
		s.addModel(message.Model)
	}
	for _, block := range blocks {
		switch block.Type {
		case "text":
			if strings.TrimSpace(block.Text) == "" {
				continue
			}
			if s.Events[index].Text != "" {
				s.Events[index].Text += "\n"
			}
			s.Events[index].Text += block.Text
		case "tool_use":
			if block.ID != "" && p.seenToolUses[block.ID] {
				continue
			}
			p.seenToolUses[block.ID] = true
			p.toolCallGroups[block.ID] = group
			input := decodeAny(block.Input)
			s.emit(Event{
				Kind: model.EventToolCall, TS: ts, Tool: block.Name, CallID: block.ID,
				Input: input, Cwd: entry.Cwd, Group: group, Paths: toolPaths(input),
			})
		}
	}
}

func (p *claudeParser) user(entry claudeLine, ts time.Time) {
	s := p.session
	var text string
	if json.Unmarshal(entry.Message.Content, &text) == nil {
		if !entry.IsMeta && !entry.IsCompactSummary && strings.TrimSpace(text) != "" {
			s.emit(Event{Kind: model.EventUser, TS: ts, Text: text, Cwd: entry.Cwd})
		}
		return
	}
	var prompt []string
	for _, block := range decodeBlocks(entry.Message.Content) {
		switch block.Type {
		case "tool_result":
			s.emit(Event{
				Kind: model.EventToolResult, TS: ts, CallID: block.ToolUseID, Text: blockText(block.Content),
				IsError: boolPtr(block.IsError), Cwd: entry.Cwd, Group: p.toolCallGroups[block.ToolUseID],
			})
		case "text":
			if strings.TrimSpace(block.Text) != "" {
				prompt = append(prompt, block.Text)
			}
		}
	}
	if len(prompt) > 0 && !entry.IsMeta && !entry.IsCompactSummary {
		s.emit(Event{Kind: model.EventUser, TS: ts, Text: strings.Join(prompt, "\n"), Cwd: entry.Cwd})
	}
}

func (u claudeUsage) normalize(lineSpeed string) model.Usage {
	usage := model.Usage{
		Input:       u.InputTokens,
		CacheRead:   u.CacheReadInputTokens,
		Output:      u.OutputTokens,
		Speed:       u.Speed,
		ServiceTier: u.ServiceTier,
	}
	if usage.Speed == "" {
		usage.Speed = lineSpeed
	}
	if u.CacheCreation != nil && u.CacheCreation.Ephemeral5m+u.CacheCreation.Ephemeral1h > 0 {
		usage.CacheWrite5m = u.CacheCreation.Ephemeral5m
		usage.CacheWrite1h = u.CacheCreation.Ephemeral1h
	} else {
		usage.CacheWrite5m = u.CacheCreationInputTokens
	}
	if u.OutputTokensDetails != nil {
		usage.Reasoning = u.OutputTokensDetails.ThinkingTokens
	}
	return usage
}

func decodeBlocks(raw json.RawMessage) []claudeBlock {
	var blocks []claudeBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	return blocks
}

func decodeAny(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return string(raw)
	}
	return value
}

func blockText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []string
	for _, block := range decodeBlocks(raw) {
		if block.Type == "text" && block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "\n")
}
