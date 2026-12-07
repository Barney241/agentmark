package transcript

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/redact"
)

const ActiveGap = 120 * time.Second

type Source struct {
	Session *Session
	Match   model.MatchMethod
	Tasks   []string
}

type Options struct {
	AssignmentTaskID string
	TaskID           string
	RootCommit       string
	TaskDir          string
	Since            time.Time
	Redactor         *redact.Redactor
	Attribute        func(cwd string, paths []string) string
}

type Report struct {
	Unreadable int
	Agents     int
	Events     int
	Shared     int
	Redactions map[string]int
}

type agentBuild struct {
	source Source
	agent  model.Agent
	events []model.Event
	native bool
}

func Normalize(sources []Source, opts Options) (*model.Trajectory, Report) {
	builds := orderAgents(sources)
	ids := map[*Session]string{}
	for i := range builds {
		builds[i].agent.ID = fmt.Sprintf("a%d", i+1)
		ids[builds[i].source.Session] = builds[i].agent.ID
	}
	linkNativeParents(builds)
	spawns := map[string]string{}
	for _, build := range builds {
		if build.source.Session.SpawnToolUseID != "" {
			spawns[build.source.Session.SpawnToolUseID] = build.agent.ID
		}
	}
	report := Report{}
	var events []model.Event
	for i := range builds {
		build := &builds[i]
		report.Unreadable += build.source.Session.Unreadable
		build.events = buildEvents(build, opts, spawns, &report)
		finishAgent(build, opts)
		events = append(events, build.events...)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].TS < events[j].TS })
	for i := range events {
		events[i].Seq = int64(i + 1)
	}
	stitch(builds)
	trajectory := &model.Trajectory{
		Version:          model.TrajectoryVersion,
		ParserVersion:    ParserVersion,
		AssignmentTaskID: opts.AssignmentTaskID,
		TaskID:           opts.TaskID,
		RootCommit:       opts.RootCommit,
		Agents:           make([]model.Agent, 0, len(builds)),
		Events:           events,
	}
	for _, build := range builds {
		trajectory.Agents = append(trajectory.Agents, build.agent)
	}
	if trajectory.Events == nil {
		trajectory.Events = []model.Event{}
	}
	report.Agents = len(trajectory.Agents)
	report.Events = len(trajectory.Events)
	if opts.Redactor != nil {
		report.Redactions = opts.Redactor.Counts()
	}
	return trajectory, report
}

func orderAgents(sources []Source) []agentBuild {
	builds := make([]agentBuild, 0, len(sources))
	for _, source := range sources {
		if source.Session != nil {
			builds = append(builds, agentBuild{source: source})
		}
	}
	sort.SliceStable(builds, func(i, j int) bool {
		a, b := builds[i].source.Session, builds[j].source.Session
		if a.Subagent != b.Subagent {
			return !a.Subagent
		}
		return a.FirstTS.Before(b.FirstTS)
	})
	return builds
}

func linkNativeParents(builds []agentBuild) {
	for i := range builds {
		child := builds[i].source.Session
		builds[i].agent.Kind = model.AgentMain
		if child.Subagent {
			builds[i].agent.Kind = model.AgentSubagent
		}
		builds[i].agent.ParentLink = model.ParentNone
		if !child.Subagent || child.ParentSession == "" {
			continue
		}
		for j := range builds {
			parent := builds[j].source.Session
			if i == j || parent.Provider != child.Provider || parent.SessionID != child.ParentSession {
				continue
			}
			if parent.Subagent && child.Provider == ProviderClaude {
				continue
			}
			id := builds[j].agent.ID
			builds[i].agent.Parent = &id
			builds[i].agent.ParentLink = model.ParentNative
			builds[i].native = true
			break
		}
	}
}

func buildEvents(build *agentBuild, opts Options, spawns map[string]string, report *Report) []model.Event {
	session := build.source.Session
	multiTask := len(build.source.Tasks) > 1 && opts.Attribute != nil
	splitShare := shareSplitter(build.source.Tasks, opts.TaskID)
	groupPaths := map[string][]string{}
	for _, event := range session.Events {
		if event.Group != "" {
			groupPaths[event.Group] = append(groupPaths[event.Group], event.Paths...)
		}
	}
	turn := 0
	var out []model.Event
	for _, raw := range session.Events {
		ts := raw.TS
		if ts.IsZero() {
			ts = session.FirstTS
		}
		if !opts.Since.IsZero() && !ts.IsZero() && ts.Before(opts.Since) {
			continue
		}
		shared := false
		if multiTask {
			paths := raw.Paths
			if raw.Group != "" {
				paths = groupPaths[raw.Group]
			}
			switch owner := opts.Attribute(raw.Cwd, paths); owner {
			case opts.TaskID:
			case "":
				shared = true
			default:
				continue
			}
		}
		if raw.Kind == model.EventUser {
			turn++
		}
		event := model.Event{
			Agent: build.agent.ID, Turn: max(1, turn), TS: formatTS(ts), Kind: raw.Kind,
			Model: raw.Model, Tool: raw.Tool, CallID: raw.CallID, IsError: raw.IsError, Shared: shared,
		}
		if raw.Usage != nil {
			usage := *raw.Usage
			if shared {
				usage = splitShare(usage)
			}
			event.Usage = &usage
		}
		if shared {
			report.Shared++
		}
		event.Text = limitText(raw.Kind, redactString(opts.Redactor, raw.Text))
		if raw.Input != nil {
			input := cloneJSON(raw.Input)
			if opts.Redactor != nil {
				input = opts.Redactor.Value(input)
			}
			if raw.Kind == model.EventToolCall {
				event.AddedLineHashes = AddedLineHashes(raw.Tool, input)
			}
			event.Input, _ = TruncateInput(input, MaxToolInputBytes)
		}
		out = append(out, event)
		if child, ok := spawns[raw.CallID]; ok && raw.Kind == model.EventToolCall && raw.CallID != "" {
			out = append(out, model.Event{Agent: build.agent.ID, Turn: max(1, turn), TS: formatTS(ts), Kind: model.EventSpawn, Child: child, Shared: shared})
		}
	}
	return out
}

func shareSplitter(tasks []string, taskID string) func(model.Usage) model.Usage {
	sorted := slices.Clone(tasks)
	slices.Sort(sorted)
	n := int64(len(sorted))
	position := int64(slices.Index(sorted, taskID))
	if n < 2 || position < 0 {
		return func(usage model.Usage) model.Usage { return usage }
	}
	part := func(total int64) int64 {
		share := total / n
		if position < total%n {
			share++
		}
		return share
	}
	return func(usage model.Usage) model.Usage {
		usage.Input = part(usage.Input)
		usage.CacheWrite5m = part(usage.CacheWrite5m)
		usage.CacheWrite1h = part(usage.CacheWrite1h)
		usage.CacheRead = part(usage.CacheRead)
		usage.Output = part(usage.Output)
		usage.Reasoning = part(usage.Reasoning)
		return usage
	}
}

func redactString(redactor *redact.Redactor, text string) string {
	if redactor == nil {
		return text
	}
	return redactor.String(text)
}

func limitText(kind model.EventKind, text string) string {
	if kind == model.EventToolResult {
		return TruncateMiddle(text, MaxToolResultBytes)
	}
	return TruncateMiddle(text, MaxTextBytes)
}

func cloneJSON(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = cloneJSON(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneJSON(item)
		}
		return out
	default:
		return value
	}
}

func finishAgent(build *agentBuild, opts Options) {
	session := build.source.Session
	agent := &build.agent
	agent.Provider = session.Provider
	agent.Harness = session.Harness
	if agent.Harness == "" {
		agent.Harness = HarnessUnknown
	}
	agent.Originator = session.Originator
	agent.Match = build.source.Match
	agent.SessionID = session.SessionID
	if session.Subagent && session.AgentID != "" {
		agent.SessionID = session.AgentID
	}
	agent.SourceSHA256 = session.SHA256
	agent.Effort = session.Effort
	cwd := ""
	if len(session.Cwds) > 0 {
		cwd = session.Cwds[0]
	}
	agent.Cwd = DisplayCwd(cwd, opts.TaskDir, build.source.Match == model.MatchRootCommit)
	agent.Models = []string{}
	hasAssistant, hasUsage := false, false
	for _, event := range build.events {
		if event.Kind == model.EventAssistant {
			hasAssistant = true
		}
		if event.Usage != nil {
			hasUsage = true
			if event.Model != "" && !slices.Contains(agent.Models, event.Model) {
				agent.Models = append(agent.Models, event.Model)
			}
		}
	}
	agent.Unpriced = hasAssistant && !hasUsage
	if len(build.events) > 0 {
		agent.FirstTS = build.events[0].TS
		agent.LastTS = build.events[0].TS
		for _, event := range build.events {
			if event.TS < agent.FirstTS {
				agent.FirstTS = event.TS
			}
			if event.TS > agent.LastTS {
				agent.LastTS = event.TS
			}
		}
	} else {
		agent.FirstTS = formatTS(session.FirstTS)
		agent.LastTS = formatTS(session.LastTS)
	}
}

func DisplayCwd(cwd, taskDir string, sameRepo bool) string {
	if cwd == "" {
		return "<outside>"
	}
	if taskDir != "" {
		clean, task := filepath.Clean(cwd), filepath.Clean(taskDir)
		if clean == task {
			return "<task>"
		}
		if rel, err := filepath.Rel(task, clean); err == nil && !strings.HasPrefix(rel, "..") {
			return "<task>/" + filepath.ToSlash(rel)
		}
	}
	if sameRepo {
		return "<task>/../" + filepath.Base(cwd)
	}
	return "<outside>"
}

func stitch(builds []agentBuild) {
	type window struct {
		index     int
		first     time.Time
		intervals []model.Interval
	}
	windows := make([]window, 0, len(builds))
	for i, build := range builds {
		var stamps []time.Time
		for _, event := range build.events {
			if ts := parseTime(event.TS); !ts.IsZero() {
				stamps = append(stamps, ts)
			}
		}
		if len(stamps) == 0 {
			continue
		}
		slices.SortFunc(stamps, func(a, b time.Time) int { return a.Compare(b) })
		windows = append(windows, window{index: i, first: stamps[0], intervals: ActiveIntervals(stamps)})
	}
	sort.SliceStable(windows, func(i, j int) bool { return windows[i].first.Before(windows[j].first) })
	root := -1
	for _, w := range windows {
		if builds[w.index].agent.Kind == model.AgentMain {
			root = w.index
			break
		}
	}
	for position, w := range windows {
		agent := &builds[w.index].agent
		if builds[w.index].native || w.index == root {
			continue
		}
		for _, earlier := range windows[:position] {
			if earlier.first.Equal(w.first) || !insideAny(w.first, earlier.intervals) {
				continue
			}
			id := builds[earlier.index].agent.ID
			agent.Parent = &id
			agent.ParentLink = model.ParentTime
			break
		}
	}
}

func insideAny(ts time.Time, intervals []model.Interval) bool {
	for _, interval := range intervals {
		if !ts.Before(interval.Start) && !ts.After(interval.End) {
			return true
		}
	}
	return false
}

func ActiveIntervals(sorted []time.Time) []model.Interval {
	var intervals []model.Interval
	for i, ts := range sorted {
		if i == 0 || ts.Sub(intervals[len(intervals)-1].End) > ActiveGap {
			intervals = append(intervals, model.Interval{Start: ts, End: ts})
			continue
		}
		if ts.After(intervals[len(intervals)-1].End) {
			intervals[len(intervals)-1].End = ts
		}
	}
	return intervals
}

func formatTS(ts time.Time) string {
	if ts.IsZero() {
		return ""
	}
	return ts.UTC().Format("2006-01-02T15:04:05.000Z")
}

func ParseTS(value string) time.Time { return parseTime(value) }

func (r Report) UnreadableLines() string {
	if r.Unreadable == 1 {
		return "1 unreadable line"
	}
	return fmt.Sprintf("%d unreadable lines", r.Unreadable)
}
