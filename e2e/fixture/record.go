package fixture

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/grade"
)

type Recording struct {
	Live     Live
	Meta     Meta
	Diff     []byte
	Answers  [2]string
	Expected *Expected
}

type recordRedactor struct {
	live       Live
	transcript grade.TrialRedactor
	plain      grade.TrialRedactor
}

func newRecordRedactor(live Live) (recordRedactor, error) {
	trial := grade.TrialDir{Workdir: live.TaskDir, Root: filepath.Dir(live.TaskDir), Token: live.TaskToken}
	transcript, err := grade.NewTrialRedactor(trial, live.StartedAt)
	if err != nil {
		return recordRedactor{}, err
	}
	plain := transcript
	plain.Started = time.Time{}
	return recordRedactor{live: live, transcript: transcript, plain: plain}, nil
}

func (r recordRedactor) placeholders(text string) string {
	pairs := []string{}
	if r.live.ClaudeConfigDir != "" {
		pairs = append(pairs, r.live.ClaudeConfigDir, ClaudeDirPlaceholder)
	}
	if r.live.Home != "" {
		pairs = append(pairs, r.live.Home, HomePlaceholder)
	}
	if r.live.MCPToken != "" {
		pairs = append(pairs, r.live.MCPToken, MCPTokenPlaceholder)
	}
	if r.live.ServerURL != "" {
		pairs = append(pairs, r.live.ServerURL, ServerURLPlaceholder)
	}
	if len(pairs) == 0 {
		return text
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

func (r recordRedactor) Transcript(text string) string {
	return r.transcript.Text(r.placeholders(text))
}

func (r recordRedactor) Plain(text string) string {
	return r.plain.Text(r.placeholders(text))
}

func Record(dir string, rec Recording) (*Fixture, error) {
	if rec.Meta.TaskID == "" || rec.Meta.Run == "" {
		return nil, errors.New("record: task_id and run are required")
	}
	redactor, err := newRecordRedactor(rec.Live)
	if err != nil {
		return nil, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := copyTranscripts(redactor, ProviderClaude, rec.Live.ClaudeConfigDir, "projects", dir); err != nil {
		return nil, err
	}
	if err := copyTranscripts(redactor, ProviderCodex, rec.Live.CodexHome, "sessions", dir); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, DiffFile), []byte(redactor.Plain(string(rec.Diff))), 0o644); err != nil {
		return nil, err
	}
	answers := []string{redactor.Plain(rec.Answers[0]), redactor.Plain(rec.Answers[1])}
	if err := writeJSON(filepath.Join(dir, AnswersFile), answers); err != nil {
		return nil, err
	}
	if err := writeJSON(filepath.Join(dir, MetaFile), rec.Meta); err != nil {
		return nil, err
	}
	if rec.Expected != nil {
		if err := WriteExpected(dir, *rec.Expected); err != nil {
			return nil, err
		}
	}
	fx, err := Load(dir)
	if err != nil {
		return nil, err
	}
	if err := fx.WriteGolden(); err != nil {
		return nil, err
	}
	return fx, WriteManifest(dir)
}

func copyTranscripts(redactor recordRedactor, provider, home, sub, dir string) error {
	if home == "" {
		return nil
	}
	root := filepath.Join(home, sub)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".jsonl" {
			return err
		}
		rel, err := filepath.Rel(home, path)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(dir, TranscriptsDir, provider, redactor.Plain(filepath.ToSlash(rel)))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, []byte(redactor.Transcript(string(raw))), 0o644)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("copy %s transcripts: %w", provider, err)
	}
	return nil
}
