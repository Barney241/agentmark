package model

import "encoding/json"

const TrajectoryVersion = 1

type Trajectory struct {
	Version          int     `json:"version"`
	ParserVersion    string  `json:"parser_version"`
	AssignmentTaskID string  `json:"assignment_task_id"`
	TaskID           string  `json:"task_id"`
	RootCommit       string  `json:"root_commit"`
	Agents           []Agent `json:"agents"`
	Events           []Event `json:"events"`
}

type AgentKind string

const (
	AgentMain     AgentKind = "main"
	AgentSubagent AgentKind = "subagent"
)

type ParentLink string

const (
	ParentNative ParentLink = "native"
	ParentTime   ParentLink = "time"
	ParentNone   ParentLink = "none"
)

type MatchMethod string

const (
	MatchRootCommit MatchMethod = "root_commit"
	MatchToken      MatchMethod = "token"
	MatchParent     MatchMethod = "parent"
)

type Agent struct {
	ID           string      `json:"id"`
	Provider     string      `json:"provider"`
	Harness      string      `json:"harness"`
	Originator   string      `json:"originator,omitempty"`
	Kind         AgentKind   `json:"kind"`
	Parent       *string     `json:"parent"`
	ParentLink   ParentLink  `json:"parent_link"`
	Match        MatchMethod `json:"match"`
	SessionID    string      `json:"session_id"`
	SourceSHA256 string      `json:"source_sha256"`
	Cwd          string      `json:"cwd"`
	Models       []string    `json:"models"`
	Effort       string      `json:"effort,omitempty"`
	Unpriced     bool        `json:"unpriced"`
	FirstTS      string      `json:"first_ts"`
	LastTS       string      `json:"last_ts"`
}

type EventKind string

const (
	EventUser       EventKind = "user"
	EventAssistant  EventKind = "assistant"
	EventToolCall   EventKind = "tool_call"
	EventToolResult EventKind = "tool_result"
	EventCompaction EventKind = "compaction"
	EventSpawn      EventKind = "spawn"
)

type Usage struct {
	Input        int64  `json:"input"`
	CacheWrite5m int64  `json:"cache_write_5m"`
	CacheWrite1h int64  `json:"cache_write_1h"`
	CacheRead    int64  `json:"cache_read"`
	Output       int64  `json:"output"`
	Reasoning    int64  `json:"reasoning,omitempty"`
	Speed        string `json:"speed,omitempty"`
	ServiceTier  string `json:"service_tier,omitempty"`
}

type Event struct {
	Seq             int64           `json:"seq"`
	Agent           string          `json:"agent"`
	Turn            int             `json:"turn,omitempty"`
	TS              string          `json:"ts"`
	Kind            EventKind       `json:"kind"`
	Text            string          `json:"text,omitempty"`
	Model           string          `json:"model,omitempty"`
	Usage           *Usage          `json:"usage,omitempty"`
	Tool            string          `json:"tool,omitempty"`
	CallID          string          `json:"call_id,omitempty"`
	Input           json.RawMessage `json:"input,omitempty"`
	AddedLineHashes []string        `json:"added_line_hashes,omitempty"`
	IsError         *bool           `json:"is_error,omitempty"`
	Child           string          `json:"child,omitempty"`
	Shared          bool            `json:"shared,omitempty"`
}
