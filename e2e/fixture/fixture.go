package fixture

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	MetaFile       = "fixture.json"
	DiffFile       = "diff.patch"
	AnswersFile    = "answers.json"
	ExpectedFile   = "expected.json"
	GoldenFile     = "golden.trajectory.json"
	ManifestFile   = "MANIFEST.sha256"
	TranscriptsDir = "transcripts"
	JudgeDir       = "judge"

	ProviderClaude = "claude"
	ProviderCodex  = "codex"
)

type Meta struct {
	TaskID       string  `json:"task_id"`
	Run          string  `json:"run"`
	Agent        string  `json:"agent"`
	Model        string  `json:"model"`
	AgentVersion string  `json:"agent_version,omitempty"`
	Setup        string  `json:"setup"`
	WallS        float64 `json:"wall_s"`
	CostUSD      float64 `json:"cost_usd"`
}

type Expected struct {
	Total  float64            `json:"total"`
	Scores map[string]float64 `json:"scores"`
	Tests  ExpectedTests      `json:"tests"`
}

type ExpectedTests struct {
	Passed int `json:"passed"`
	Total  int `json:"total"`
}

type Fixture struct {
	Dir  string
	Meta Meta
}

func Load(dir string) (*Fixture, error) {
	fx := &Fixture{Dir: dir}
	if err := readJSON(filepath.Join(dir, MetaFile), &fx.Meta); err != nil {
		return nil, err
	}
	if fx.Meta.TaskID == "" || fx.Meta.Run == "" {
		return nil, fmt.Errorf("%s: task_id and run are required", filepath.Join(dir, MetaFile))
	}
	return fx, nil
}

func Discover(root string) ([]*Fixture, error) {
	metas, err := filepath.Glob(filepath.Join(root, "*", "*", MetaFile))
	if err != nil {
		return nil, err
	}
	sort.Strings(metas)
	fixtures := make([]*Fixture, 0, len(metas))
	for _, meta := range metas {
		fx, err := Load(filepath.Dir(meta))
		if err != nil {
			return nil, err
		}
		fixtures = append(fixtures, fx)
	}
	return fixtures, nil
}

func OnePerTask(fixtures []*Fixture) []*Fixture {
	seen := map[string]bool{}
	var picked []*Fixture
	for _, fx := range fixtures {
		if !seen[fx.Meta.TaskID] {
			seen[fx.Meta.TaskID] = true
			picked = append(picked, fx)
		}
	}
	return picked
}

func (f *Fixture) Name() string { return f.Meta.TaskID + "/" + f.Meta.Run }

func (f *Fixture) path(name string) string { return filepath.Join(f.Dir, name) }

func (f *Fixture) Diff() ([]byte, error) { return os.ReadFile(f.path(DiffFile)) }

func (f *Fixture) Answers() ([2]string, error) {
	var answers [2]string
	var list []string
	if err := readJSON(f.path(AnswersFile), &list); err != nil {
		return answers, err
	}
	if len(list) != 2 {
		return answers, fmt.Errorf("%s: want 2 answers, got %d", f.path(AnswersFile), len(list))
	}
	copy(answers[:], list)
	return answers, nil
}

func (f *Fixture) Expected() (Expected, error) {
	var expected Expected
	return expected, readJSON(f.path(ExpectedFile), &expected)
}

func (f *Fixture) HasExpected() bool {
	_, err := os.Stat(f.path(ExpectedFile))
	return err == nil
}

func (f *Fixture) JudgeDir() string { return f.path(JudgeDir) }

type TranscriptFile struct {
	Provider string
	Rel      string
	Path     string
}

func (f *Fixture) Transcripts() ([]TranscriptFile, error) {
	root := f.path(TranscriptsDir)
	var files []TranscriptFile
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".jsonl" {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		provider, inner, _ := strings.Cut(filepath.ToSlash(rel), "/")
		files = append(files, TranscriptFile{Provider: provider, Rel: inner, Path: path})
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s has no %s/ dir", f.Dir, TranscriptsDir)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, err
}

func readJSON(path string, into any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func WriteExpected(dir string, expected Expected) error {
	return writeJSON(filepath.Join(dir, ExpectedFile), expected)
}
