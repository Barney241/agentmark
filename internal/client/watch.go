package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"sort"
	"time"

	"github.com/Barney241/agentmark/internal/discover"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/redact"
	"github.com/Barney241/agentmark/internal/transcript"
)

const (
	CodeCursorMismatch   = "cursor_mismatch"
	CodeDeadlinePassed   = "deadline_passed"
	DefaultDeltaBytes    = 1536 << 10
	WatchConsentPrompt   = "Stream redacted transcript deltas live? [y/N] "
	WatchExplanation     = "agentmark watch uploads, about every 15 s, the new events of the agent transcripts that belong to your task repos: messages, tool calls and token usage, redacted on this machine exactly like submit. The server keeps only running totals (cost, tokens, active agents) for the leaderboard; your final submit replaces them. Stop any time with Ctrl-C."
	livePathFormat       = "/api/am/live/%s"
	liveEnvelopeOverhead = 4 << 10
	OmittedEventText     = "[event too large for the live stream; its content arrives with submit]"
)

type LiveDelta struct {
	ParserVersion string           `json:"parser_version"`
	Agents        []model.Agent    `json:"agents"`
	Events        []model.Event    `json:"events"`
	Cursor        map[string]int64 `json:"cursor"`
	Omitted       int              `json:"-"`
}

type LiveSnapshot struct {
	CostUSD      float64          `json:"cost_usd"`
	Tokens       map[string]int64 `json:"tokens"`
	ActiveAgents int              `json:"active_agents"`
}

type LiveResult struct {
	Cursor map[string]int64 `json:"cursor"`
	Live   LiveSnapshot     `json:"live"`
}

type CursorMismatch struct {
	Cursor map[string]int64
}

func (e *CursorMismatch) Error() string { return "the server cursor moved; resending from it" }

func (c *Client) Live(ctx context.Context, assignmentID string, delta LiveDelta) (LiveResult, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	encoded, err := json.Marshal(delta)
	if err != nil {
		return LiveResult{}, err
	}
	req, err := c.request(ctx, http.MethodPost, c.Server+fmt.Sprintf(livePathFormat, assignmentID), bytes.NewReader(encoded), "application/json")
	if err != nil {
		return LiveResult{}, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return LiveResult{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	if err != nil {
		return LiveResult{}, err
	}
	if resp.StatusCode == http.StatusOK {
		var result LiveResult
		return result, json.Unmarshal(raw, &result)
	}
	var mismatch struct {
		Error  string           `json:"error"`
		Cursor map[string]int64 `json:"cursor"`
	}
	if resp.StatusCode == http.StatusConflict && json.Unmarshal(raw, &mismatch) == nil && mismatch.Error == CodeCursorMismatch {
		return LiveResult{}, &CursorMismatch{Cursor: mismatch.Cursor}
	}
	apiErr := &APIError{Status: resp.StatusCode}
	if json.Unmarshal(raw, apiErr) != nil || apiErr.Code == "" {
		apiErr.Code = http.StatusText(resp.StatusCode)
	}
	return LiveResult{}, apiErr
}

func AgentKey(agent model.Agent) string { return agent.Provider + ":" + agent.SessionID }

type TrajectoryInput struct {
	Task        LocalTask
	StartedAt   time.Time
	Now         time.Time
	ExtraRoots  []string
	OtherTasks  []discover.TaskRef
	RedactExtra []string
}

func BuildTrajectory(ctx context.Context, in TrajectoryInput) (*model.Trajectory, error) {
	redactor, err := redact.ForCurrentUser(in.RedactExtra, []string{in.Task.Meta.TaskToken}, nil)
	if err != nil {
		return nil, err
	}
	target := discover.TaskRef{ID: in.Task.Meta.TaskID, RootCommit: in.Task.Root, Token: in.Task.Meta.TaskToken, Dir: in.Task.Dir}
	query := discover.Query{
		RootCommit: in.Task.Root, TaskToken: in.Task.Meta.TaskToken, TaskID: in.Task.Meta.TaskID, TaskDir: in.Task.Dir,
		WindowStart: in.StartedAt.Add(-discover.WindowLead), WindowEnd: in.Now, ExtraRoots: in.ExtraRoots, OtherTasks: in.OtherTasks,
	}
	matches, err := discover.Default.Get().Find(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("transcript discovery: %w", err)
	}
	scanner := discover.NewScanner()
	trajectory, _ := scanner.Build(ctx, matches, query, transcript.Options{
		AssignmentTaskID: in.Task.Meta.AssignmentTaskID, Redactor: redactor,
		Attribute: scanner.Attributor(ctx, append([]discover.TaskRef{target}, in.OtherTasks...)),
	})
	if trajectory == nil {
		trajectory = &model.Trajectory{}
	}
	return trajectory, nil
}

func PendingDelta(trajectory *model.Trajectory, cursor map[string]int64, maxBytes int) LiveDelta {
	delta := LiveDelta{ParserVersion: transcript.ParserVersion, Agents: trajectory.Agents, Events: []model.Event{}, Cursor: copyCursor(cursor)}
	if delta.Agents == nil {
		delta.Agents = []model.Agent{}
	}
	keys := map[string]string{}
	for _, agent := range trajectory.Agents {
		keys[agent.ID] = AgentKey(agent)
	}
	events := append([]model.Event(nil), trajectory.Events...)
	sort.SliceStable(events, func(i, j int) bool { return events[i].Seq < events[j].Seq })
	seen := map[string]int64{}
	size := liveEnvelopeOverhead + encodedSize(delta.Agents)
	room := maxBytes - size
	for _, event := range events {
		key, ok := keys[event.Agent]
		if !ok {
			continue
		}
		seen[key]++
		if seen[key] <= cursor[key] {
			continue
		}
		eventSize := encodedSize(event)
		if eventSize > room {
			event = withoutContent(event)
			eventSize = encodedSize(event)
			delta.Omitted++
		}
		if size+eventSize > maxBytes && len(delta.Events) > 0 {
			break
		}
		size += eventSize
		delta.Events = append(delta.Events, event)
	}
	return delta
}

func withoutContent(event model.Event) model.Event {
	event.Text = OmittedEventText
	event.Input = nil
	event.AddedLineHashes = nil
	return event
}

func copyCursor(cursor map[string]int64) map[string]int64 {
	out := map[string]int64{}
	maps.Copy(out, cursor)
	return out
}

func encodedSize(value any) int {
	encoded, _ := json.Marshal(value)
	return len(encoded) + 1
}
