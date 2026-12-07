package transcript

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/Barney241/agentmark/internal/model"
)

type cursorLine struct {
	Role      string          `json:"role"`
	Type      string          `json:"type"`
	Timestamp json.RawMessage `json:"timestamp"`
	CreatedAt json.RawMessage `json:"createdAt"`
	Cwd       string          `json:"cwd"`
	Model     string          `json:"model"`
	Content   json.RawMessage `json:"content"`
	Text      string          `json:"text"`
	Message   *struct {
		Role    string          `json:"role"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *claudeUsage    `json:"usage"`
	} `json:"message"`
	Usage *claudeUsage `json:"usage"`
}

var cursorPlainSpeaker = regexp.MustCompile(`(?mi)^(user|assistant|human|ai|a)\s*:\s*`)

func parseCursor(session *Session, raw []byte) {
	jsonLines, otherLines := 0, 0
	forEachLine(raw, func(line []byte) bool {
		var entry cursorLine
		if line[0] != '{' || json.Unmarshal(line, &entry) != nil {
			otherLines++
			return true
		}
		jsonLines++
		cursorEntry(session, entry)
		return true
	})
	if jsonLines == 0 && otherLines > 0 {
		cursorPlainText(session, string(raw))
	}
}

func cursorEntry(session *Session, entry cursorLine) {
	role := firstNonEmpty(entry.Role, entry.Type)
	content := entry.Content
	modelID := entry.Model
	usage := entry.Usage
	if entry.Message != nil {
		role = firstNonEmpty(entry.Message.Role, role)
		content = entry.Message.Content
		modelID = firstNonEmpty(entry.Message.Model, modelID)
		if entry.Message.Usage != nil {
			usage = entry.Message.Usage
		}
	}
	ts := parseTime(rawTimeString(firstRaw(entry.Timestamp, entry.CreatedAt)))
	session.addCwd(entry.Cwd)
	text := strings.TrimSpace(firstNonEmpty(blockText(content), entry.Text))
	switch strings.ToLower(role) {
	case "user", "human":
		if text != "" {
			session.emit(Event{Kind: model.EventUser, TS: ts, Text: text, Cwd: entry.Cwd})
		}
	case "assistant", "ai":
		event := Event{Kind: model.EventAssistant, TS: ts, Text: text, Model: modelID, Cwd: entry.Cwd}
		if usage != nil {
			normalized := usage.normalize("")
			event.Usage = &normalized
		}
		session.emit(event)
		for _, block := range decodeBlocks(content) {
			if block.Type == "tool_use" || block.Type == "tool-call" || block.Type == "tool_call" {
				input := decodeAny(block.Input)
				session.emit(Event{Kind: model.EventToolCall, TS: ts, Tool: block.Name, CallID: block.ID, Input: input, Cwd: entry.Cwd, Paths: toolPaths(input)})
			}
		}
	}
}

func cursorPlainText(session *Session, raw string) {
	positions := cursorPlainSpeaker.FindAllStringSubmatchIndex(raw, -1)
	if len(positions) == 0 {
		if strings.TrimSpace(raw) != "" {
			session.emit(Event{Kind: model.EventUser, Text: strings.TrimSpace(raw)})
		}
		return
	}
	for i, position := range positions {
		end := len(raw)
		if i+1 < len(positions) {
			end = positions[i+1][0]
		}
		text := strings.TrimSpace(raw[position[1]:end])
		if text == "" {
			continue
		}
		kind := model.EventAssistant
		if speaker := strings.ToLower(raw[position[2]:position[3]]); speaker == "user" || speaker == "human" {
			kind = model.EventUser
		}
		session.emit(Event{Kind: kind, Text: text})
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func firstRaw(values ...json.RawMessage) json.RawMessage {
	for _, value := range values {
		if len(value) > 0 && string(value) != "null" {
			return value
		}
	}
	return nil
}

func rawTimeString(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var millis int64
	if json.Unmarshal(raw, &millis) == nil && millis > 0 {
		return unixMillisRFC3339(millis)
	}
	return ""
}
