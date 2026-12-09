package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Barney241/agentmark/internal/discover"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/redact"
	"github.com/Barney241/agentmark/internal/transcript"
)

const (
	MaxUploadBytes    = 25 << 20
	MaxAnswerChars    = 600
	IdempotencyFile   = "submit-key"
	PreviewFile       = "upload-preview.json"
	NoTranscriptsLine = "no transcripts found: process and efficiency will score 0"
	EmptyDiffLine     = "no changes; this scores 0 correctness"
	ConsentPrompt     = "Upload this? [y/N] "
)

var Questions = []string{
	"In two or three sentences: what did you change, and why this approach?",
	"Name one edge case your change handles and where in the diff it is handled.",
}

var ErrTooLarge = errors.New("the upload is over 25 MB even after shrinking the trajectory; remove large files from the diff")

type TranscriptSummary struct {
	Provider string    `json:"provider"`
	File     string    `json:"file"`
	Agents   int       `json:"agents"`
	Turns    int       `json:"turns"`
	Tokens   int64     `json:"tokens"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Method   string    `json:"match_method"`
}

type Payload struct {
	Meta        SubmissionMeta      `json:"meta"`
	Diff        Diff                `json:"-"`
	Patch       []byte              `json:"-"`
	Trajectory  []byte              `json:"-"`
	Decoded     *model.Trajectory   `json:"-"`
	Transcripts []TranscriptSummary `json:"transcripts"`
	Searched    []string            `json:"-"`
	Size        int                 `json:"upload_bytes"`
}

type PayloadInput struct {
	Task        LocalTask
	Diff        Diff
	Answers     []model.Answer
	StartedAt   time.Time
	Now         time.Time
	ExtraRoots  []string
	OtherTasks  []discover.TaskRef
	RedactExtra []string
	Version     string
}

func BuildPayload(ctx context.Context, in PayloadInput) (Payload, error) {
	redactor, err := redact.ForCurrentUser(in.RedactExtra, []string{in.Task.Meta.TaskToken}, nil)
	if err != nil {
		return Payload{}, err
	}
	query := discover.Query{
		RootCommit: in.Task.Root, TaskToken: in.Task.Meta.TaskToken, TaskID: in.Task.Meta.TaskID, TaskDir: in.Task.Dir,
		WindowStart: in.StartedAt.Add(-discover.WindowLead), WindowEnd: in.Now, ExtraRoots: in.ExtraRoots, OtherTasks: in.OtherTasks,
	}
	matches, err := discover.Default.Get().Find(ctx, query)
	if err != nil {
		return Payload{}, fmt.Errorf("transcript discovery: %w", err)
	}
	scanner := discover.NewScanner()
	trajectory, _ := scanner.Build(ctx, matches, query, transcript.Options{
		AssignmentTaskID: in.Task.Meta.AssignmentTaskID, Redactor: redactor, Attribute: scanner.Attributor(ctx, append([]discover.TaskRef{{
			ID: in.Task.Meta.TaskID, RootCommit: in.Task.Root, Token: in.Task.Meta.TaskToken, Dir: in.Task.Dir,
		}}, in.OtherTasks...)),
	})
	if trajectory == nil {
		trajectory = &model.Trajectory{}
	}
	trajectory.AssignmentTaskID = in.Task.Meta.AssignmentTaskID
	encoded, err := transcript.Encode(trajectory)
	if err != nil {
		return Payload{}, err
	}
	patch := []byte(redactor.Patch(string(in.Diff.Patch), StartRepoKnows(ctx, in.Task.Dir, in.Task.Root)))
	if !bytes.Equal(patch, in.Diff.Patch) {
		if err := CheckPatchApplies(ctx, in.Task.Dir, in.Task.Root, patch); err != nil {
			return Payload{}, err
		}
	}
	answers := make([]model.Answer, len(in.Answers))
	for i, answer := range in.Answers {
		answers[i] = model.Answer{Q: answer.Q, A: redactor.String(answer.A)}
	}
	key, err := IdempotencyKey(in.Task.Dir)
	if err != nil {
		return Payload{}, err
	}
	payload := Payload{
		Meta: SubmissionMeta{
			AssignmentTaskID: in.Task.Meta.AssignmentTaskID, IdempotencyKey: key, ClientVersion: in.Version,
			ParserVersion: transcript.ParserVersion, Answers: answers, DiffStats: in.Diff.Stats, Redactions: redactor.Counts(),
		},
		Diff: in.Diff, Patch: patch, Trajectory: encoded, Decoded: trajectory, Transcripts: summarize(matches, trajectory),
		Searched: scanner.Present(in.ExtraRoots),
	}
	body, _, err := MultipartBody(payload.Meta, payload.Patch, payload.Trajectory)
	if err != nil {
		return Payload{}, err
	}
	payload.Size = len(body)
	if payload.Size > MaxUploadBytes {
		return payload, ErrTooLarge
	}
	return payload, nil
}

func summarize(matches []discover.Match, trajectory *model.Trajectory) []TranscriptSummary {
	type stats struct {
		turns    map[int]bool
		tokens   int64
		from, to time.Time
	}
	byAgentSession := map[string]*stats{}
	sessionOf := map[string]string{}
	for _, agent := range trajectory.Agents {
		sessionOf[agent.ID] = agent.SessionID
	}
	for _, event := range trajectory.Events {
		session := sessionOf[event.Agent]
		s := byAgentSession[session]
		if s == nil {
			s = &stats{turns: map[int]bool{}}
			byAgentSession[session] = s
		}
		if event.Turn > 0 {
			s.turns[event.Turn] = true
		}
		if event.Usage != nil {
			s.tokens += event.Usage.Input + event.Usage.Output + event.Usage.CacheRead + event.Usage.CacheWrite5m + event.Usage.CacheWrite1h
		}
		if ts, err := time.Parse(time.RFC3339Nano, event.TS); err == nil {
			if s.from.IsZero() || ts.Before(s.from) {
				s.from = ts
			}
			if ts.After(s.to) {
				s.to = ts
			}
		}
	}
	summaries := make([]TranscriptSummary, 0, len(matches))
	for _, match := range matches {
		summary := TranscriptSummary{Provider: match.Provider, File: filepath.Base(match.Path), Method: string(match.Method), Agents: 1}
		for _, agent := range trajectory.Agents {
			if agent.SessionID == match.SessionID && agent.Kind == model.AgentSubagent {
				summary.Agents++
			}
		}
		if s := byAgentSession[match.SessionID]; s != nil {
			summary.Turns, summary.Tokens, summary.From, summary.To = len(s.turns), s.tokens, s.from, s.to
		}
		summaries = append(summaries, summary)
	}
	return summaries
}

func IdempotencyKey(taskDir string) (string, error) {
	file := filepath.Join(taskDir, MetaDir, IdempotencyFile)
	if raw, err := os.ReadFile(file); err == nil && strings.TrimSpace(string(raw)) != "" {
		return strings.TrimSpace(string(raw)), nil
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	key := hex.EncodeToString(buf)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	return key, os.WriteFile(file, []byte(key+"\n"), 0o600)
}

func ClipAnswer(answer string) (string, bool) {
	answer = strings.TrimSpace(answer)
	if utf8.RuneCountInString(answer) <= MaxAnswerChars {
		return answer, false
	}
	return string([]rune(answer)[:MaxAnswerChars]), true
}

func SearchedLine(dirs []string) string {
	if len(dirs) == 0 {
		return "no Claude Code, Codex or Cursor session folders found"
	}
	return discover.NewScanner().Describe(dirs)
}

func (p Payload) WritePreview(w io.Writer) {
	fmt.Fprintln(w, "Changed files:")
	if len(p.Diff.Files) == 0 {
		fmt.Fprintln(w, "  (none)")
	}
	for _, file := range p.Diff.Files {
		if file.Note != "" {
			fmt.Fprintf(w, "  %s  (%s)\n", file.Path, file.Note)
			continue
		}
		fmt.Fprintf(w, "  %s  +%d -%d\n", file.Path, file.Added, file.Removed)
	}
	if len(p.Diff.Stats.SetupFiles) > 0 {
		fmt.Fprintf(w, "Agent setup files (names only, not uploaded): %s\n", strings.Join(p.Diff.Stats.SetupFiles, ", "))
	}
	fmt.Fprintln(w, "Transcripts:")
	fmt.Fprintln(w, "  searched "+SearchedLine(p.Searched))
	if len(p.Transcripts) == 0 {
		fmt.Fprintln(w, "  warning: "+NoTranscriptsLine)
		fmt.Fprintln(w, "  (pass --transcripts <dir> to add a location)")
	}
	for _, t := range p.Transcripts {
		fmt.Fprintf(w, "  %s %s  agents %d, turns %d, tokens %d, %s–%s, matched by %s\n",
			t.Provider, t.File, t.Agents, t.Turns, t.Tokens, clock(t.From), clock(t.To), t.Method)
	}
	fmt.Fprintln(w, "Redactions:")
	if len(p.Meta.Redactions) == 0 {
		fmt.Fprintln(w, "  (none)")
	}
	kinds := make([]string, 0, len(p.Meta.Redactions))
	for kind := range p.Meta.Redactions {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	for _, kind := range kinds {
		fmt.Fprintf(w, "  %s: %d\n", kind, p.Meta.Redactions[kind])
	}
	fmt.Fprintf(w, "Upload size: %s\n", humanBytes(p.Size))
}

type previewDocument struct {
	Meta        SubmissionMeta      `json:"meta"`
	Files       []FileChange        `json:"files"`
	Transcripts []TranscriptSummary `json:"transcripts"`
	Diff        string              `json:"diff"`
	Trajectory  *model.Trajectory   `json:"trajectory"`
	UploadBytes int                 `json:"upload_bytes"`
}

func (p Payload) SavePreview(taskDir string) (string, error) {
	doc := previewDocument{Meta: p.Meta, Files: p.Diff.Files, Transcripts: p.Transcripts, Diff: string(p.Patch), Trajectory: p.Decoded, UploadBytes: p.Size}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	file := filepath.Join(taskDir, MetaDir, PreviewFile)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	return file, os.WriteFile(file, raw, 0o600)
}

func clock(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return t.Local().Format("15:04")
}

func humanBytes(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
