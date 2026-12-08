package fixture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/transcript"
)

const goldenAssignment = "golden"

func (f *Fixture) Trajectory() (*model.Trajectory, error) {
	files, err := f.Transcripts()
	if err != nil {
		return nil, err
	}
	sources := make([]transcript.Source, 0, len(files))
	for _, file := range files {
		session, err := transcript.ParseFile(file.Path)
		if err != nil {
			return nil, err
		}
		session.Path = filepath.ToSlash(filepath.Join(file.Provider, file.Rel))
		sources = append(sources, transcript.Source{Session: session, Match: model.MatchRootCommit, Tasks: []string{f.Meta.TaskID}})
	}
	taskID := f.Meta.TaskID
	trajectory, _ := transcript.Normalize(sources, transcript.Options{
		AssignmentTaskID: goldenAssignment,
		TaskID:           taskID,
		TaskDir:          TaskDirPlaceholder,
		Since:            time.Unix(0, 0).Add(-time.Hour),
		Attribute:        func(string, []string) string { return taskID },
	})
	trajectory.AssignmentTaskID = goldenAssignment
	return trajectory, nil
}

func (f *Fixture) RenderGolden() ([]byte, error) {
	trajectory, err := f.Trajectory()
	if err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(trajectory, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func (f *Fixture) WriteGolden() error {
	rendered, err := f.RenderGolden()
	if err != nil {
		return err
	}
	return os.WriteFile(f.path(GoldenFile), rendered, 0o644)
}

func (f *Fixture) CheckGolden() error {
	rendered, err := f.RenderGolden()
	if err != nil {
		return err
	}
	want, err := os.ReadFile(f.path(GoldenFile))
	if err != nil {
		return err
	}
	if !bytes.Equal(rendered, want) {
		return fmt.Errorf("%s no longer normalizes to %s; if the parser change is intended, run `go run ./e2e/cmd/e2e golden -update` and commit the new golden file in the same PR", f.Name(), GoldenFile)
	}
	return nil
}

func (f *Fixture) Span() (time.Duration, time.Duration, error) {
	trajectory, err := f.Trajectory()
	if err != nil {
		return 0, 0, err
	}
	epoch := time.Unix(0, 0)
	var first, last time.Duration
	for i, agent := range trajectory.Agents {
		from, to := transcript.ParseTS(agent.FirstTS).Sub(epoch), transcript.ParseTS(agent.LastTS).Sub(epoch)
		if i == 0 || from < first {
			first = from
		}
		if to > last {
			last = to
		}
	}
	return first, last, nil
}
