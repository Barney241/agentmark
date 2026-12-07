package transcript

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/model"
)

type codexLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexMeta struct {
	ID             string          `json:"id"`
	SessionID      string          `json:"session_id"`
	Cwd            string          `json:"cwd"`
	Originator     string          `json:"originator"`
	ParentThreadID string          `json:"parent_thread_id"`
	Source         json.RawMessage `json:"source"`
}

type codexSource struct {
	Subagent *struct {
		ThreadSpawn *struct {
			ParentThreadID string `json:"parent_thread_id"`
		} `json:"thread_spawn"`
	} `json:"subagent"`
}

type codexTurnContext struct {
	Cwd             string `json:"cwd"`
	Model           string `json:"model"`
	Effort          string `json:"effort"`
	ReasoningEffort string `json:"reasoning_effort"`
}

type codexTokenUsage struct {
	InputTokens           int64 `json:"input_tokens"`
	CachedInputTokens     int64 `json:"cached_input_tokens"`
	CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
	TotalTokens           int64 `json:"total_tokens"`
}

type codexUsageRecord struct {
	Model string           `json:"model"`
	Usage *codexTokenUsage `json:"usage"`
}

type codexEventMsg struct {
	Type string `json:"type"`
	Info *struct {
		TotalTokenUsage *codexTokenUsage `json:"total_token_usage"`
		LastTokenUsage  *codexTokenUsage `json:"last_token_usage"`
	} `json:"info"`
}

type codexItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Name      string          `json:"name"`
	CallID    string          `json:"call_id"`
	Arguments string          `json:"arguments"`
	Input     json.RawMessage `json:"input"`
	Output    json.RawMessage `json:"output"`
	Content   json.RawMessage `json:"content"`
	Action    json.RawMessage `json:"action"`
}

type codexContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

var (
	codexWrapperMessage = regexp.MustCompile(`(?s)^<([a-z_ -]+)>.*</([a-z_ -]+)>$`)
	codexFailedExit     = regexp.MustCompile(`(?i)(?:"exit_code"\s*:\s*|exit code:?\s*|exited with code\s+)([1-9][0-9]*)`)
)

type codexParser struct {
	session         *Session
	cwd             string
	model           string
	metaSeen        bool
	hasRecords      bool
	tokenCountIndex map[int]bool
	lastTotal       codexTokenUsage
}

func parseCodex(session *Session, raw []byte) {
	parser := &codexParser{session: session, tokenCountIndex: map[int]bool{}}
	forEachLine(raw, func(line []byte) bool {
		var entry codexLine
		if err := json.Unmarshal(line, &entry); err != nil {
			session.Unreadable++
			return true
		}
		parser.line(entry)
		return true
	})
	if parser.hasRecords && len(parser.tokenCountIndex) > 0 {
		kept := session.Events[:0]
		for i, event := range session.Events {
			if !parser.tokenCountIndex[i] {
				kept = append(kept, event)
			}
		}
		session.Events = kept
	}
	session.HasUsage = false
	session.Models = nil
	for _, event := range session.Events {
		if event.Usage != nil {
			session.HasUsage = true
			session.addModel(event.Model)
		}
	}
}

func (p *codexParser) line(entry codexLine) {
	ts := parseTime(entry.Timestamp)
	s := p.session
	switch entry.Type {
	case "session_meta":
		p.meta(entry.Payload, ts)
	case "turn_context":
		var turn codexTurnContext
		if json.Unmarshal(entry.Payload, &turn) == nil {
			if turn.Cwd != "" {
				p.cwd = turn.Cwd
				s.addCwd(turn.Cwd)
			}
			if turn.Model != "" {
				p.model = turn.Model
			}
			s.noteEffort(turn.Effort)
			s.noteEffort(turn.ReasoningEffort)
		}
		s.touch(ts)
	case "compacted":
		s.emit(Event{Kind: model.EventCompaction, TS: ts, Cwd: p.cwd})
	case "token_usage_record":
		var record codexUsageRecord
		if json.Unmarshal(entry.Payload, &record) == nil && record.Usage != nil {
			p.hasRecords = true
			modelID := record.Model
			if modelID == "" {
				modelID = p.model
			}
			usage := record.Usage.normalize()
			s.emit(Event{Kind: model.EventAssistant, TS: ts, Model: modelID, Usage: &usage, Cwd: p.cwd})
		}
	case "event_msg":
		p.eventMsg(entry.Payload, ts)
	case "response_item":
		p.responseItem(entry.Payload, ts)
	}
}

func (p *codexParser) meta(payload json.RawMessage, ts time.Time) {
	s := p.session
	var meta codexMeta
	if p.metaSeen || json.Unmarshal(payload, &meta) != nil {
		return
	}
	p.metaSeen = true
	s.SessionID = meta.ID
	if s.SessionID == "" {
		s.SessionID = meta.SessionID
	}
	s.AgentID = s.SessionID
	s.Originator = meta.Originator
	if meta.Cwd != "" {
		p.cwd = meta.Cwd
		s.addCwd(meta.Cwd)
	}
	var source codexSource
	if json.Unmarshal(meta.Source, &source) == nil && source.Subagent != nil {
		s.Subagent = true
		if source.Subagent.ThreadSpawn != nil {
			s.ParentSession = source.Subagent.ThreadSpawn.ParentThreadID
		}
	}
	if s.ParentSession == "" && meta.ParentThreadID != "" && meta.ParentThreadID != s.SessionID {
		s.ParentSession = meta.ParentThreadID
		s.Subagent = true
	}
	s.touch(ts)
}

func (p *codexParser) eventMsg(payload json.RawMessage, ts time.Time) {
	var message codexEventMsg
	if json.Unmarshal(payload, &message) != nil || message.Type != "token_count" || message.Info == nil {
		return
	}
	last, total := message.Info.LastTokenUsage, message.Info.TotalTokenUsage
	if last == nil {
		return
	}
	if total != nil {
		if *total == p.lastTotal {
			return
		}
		p.lastTotal = *total
	}
	usage := last.normalize()
	p.tokenCountIndex[len(p.session.Events)] = true
	p.session.emit(Event{Kind: model.EventAssistant, TS: ts, Model: p.model, Usage: &usage, Cwd: p.cwd})
}

func (p *codexParser) responseItem(payload json.RawMessage, ts time.Time) {
	s := p.session
	var item codexItem
	if json.Unmarshal(payload, &item) != nil {
		return
	}
	switch item.Type {
	case "message":
		text := contentText(item.Content)
		switch {
		case item.Role == "user" && isCodexPrompt(text):
			s.emit(Event{Kind: model.EventUser, TS: ts, Text: text, Cwd: p.cwd})
		case item.Role == "assistant" && strings.TrimSpace(text) != "":
			s.emit(Event{Kind: model.EventAssistant, TS: ts, Text: text, Model: p.model, Cwd: p.cwd})
		}
	case "function_call":
		input := decodeArguments(item.Arguments)
		s.emit(Event{Kind: model.EventToolCall, TS: ts, Tool: item.Name, CallID: item.CallID, Input: input, Cwd: p.cwd, Group: item.CallID, Paths: toolPaths(input)})
	case "custom_tool_call":
		input := decodeAny(item.Input)
		s.emit(Event{Kind: model.EventToolCall, TS: ts, Tool: item.Name, CallID: item.CallID, Input: input, Cwd: p.cwd, Group: item.CallID, Paths: toolPaths(input)})
	case "local_shell_call":
		input := decodeAny(item.Action)
		s.emit(Event{Kind: model.EventToolCall, TS: ts, Tool: "local_shell", CallID: item.CallID, Input: input, Cwd: p.cwd, Group: item.CallID, Paths: toolPaths(input)})
	case "web_search_call":
		s.emit(Event{Kind: model.EventToolCall, TS: ts, Tool: "web_search", Input: decodeAny(item.Action), Cwd: p.cwd})
	case "function_call_output", "custom_tool_call_output", "local_shell_call_output":
		text := outputText(item.Output)
		s.emit(Event{Kind: model.EventToolResult, TS: ts, CallID: item.CallID, Text: text, IsError: boolPtr(codexFailedExit.MatchString(text)), Cwd: p.cwd, Group: item.CallID})
	}
}

func (u codexTokenUsage) normalize() model.Usage {
	input := u.InputTokens - u.CachedInputTokens
	if input < 0 {
		input = 0
	}
	return model.Usage{
		Input:        input,
		CacheRead:    u.CachedInputTokens,
		CacheWrite5m: u.CacheWriteInputTokens,
		Output:       u.OutputTokens,
		Reasoning:    u.ReasoningOutputTokens,
	}
}

func isCodexPrompt(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.HasPrefix(trimmed, "# AGENTS.md instructions") {
		return false
	}
	if match := codexWrapperMessage.FindStringSubmatch(trimmed); match != nil && match[1] == match[2] {
		return false
	}
	return true
}

func contentText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []codexContent
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var texts []string
	for _, part := range parts {
		if part.Text != "" {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func outputText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	if joined := contentText(raw); joined != "" {
		return joined
	}
	return string(raw)
}

func decodeArguments(arguments string) any {
	if arguments == "" {
		return nil
	}
	var value any
	if json.Unmarshal([]byte(arguments), &value) != nil {
		return arguments
	}
	return value
}
