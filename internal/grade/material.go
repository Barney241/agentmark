package grade

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/taskreg"
	"github.com/Barney241/agentmark/taskpack"
)

const maxTrajectoryBytes = 200 << 20

var ErrNoSubmission = errors.New("assignment has no submission")

type Material struct {
	AssignmentTask *core.Record
	TaskRecord     *core.Record
	Submission     *core.Record
	Task           *taskpack.Task
	Diff           []byte
	Trajectory     *model.Trajectory
}

func LoadMaterial(app core.App, atID string) (*Material, error) {
	at, err := app.FindRecordById("assignment_tasks", atID)
	if err != nil {
		return nil, err
	}
	taskRecord, err := app.FindRecordById("tasks", at.GetString("task"))
	if err != nil {
		return nil, err
	}
	m := &Material{AssignmentTask: at, TaskRecord: taskRecord}
	m.Task, err = snapshotTask(app, at, taskRecord)
	if err != nil {
		return nil, err
	}
	m.Task.Limits = TaskRecordLimits(taskRecord)
	submission, err := app.FindFirstRecordByFilter("submissions", "assignment_task = {:at}", dbx.Params{"at": atID})
	if err != nil {
		return m, fmt.Errorf("%w: %v", ErrNoSubmission, err)
	}
	m.Submission = submission
	if m.Diff, m.Trajectory, err = LoadSubmissionContent(app, submission); err != nil {
		return nil, err
	}
	return m, nil
}

func LoadSubmissionContent(app core.App, submission *core.Record) ([]byte, *model.Trajectory, error) {
	diff, err := readRecordFile(app, submission, "diff", maxTrajectoryBytes)
	if err != nil {
		return nil, nil, err
	}
	raw, err := readRecordFile(app, submission, "trajectory", maxTrajectoryBytes)
	if err != nil {
		return nil, nil, err
	}
	trajectory, err := decodeTrajectory(raw)
	if err != nil {
		return nil, nil, err
	}
	return diff, trajectory, nil
}

func snapshotTask(app core.App, at, taskRecord *core.Record) (*taskpack.Task, error) {
	contentHash := at.GetString("content_hash")
	if contentHash == "" {
		contentHash = taskRecord.GetString("content_hash")
	}
	dir := taskreg.SnapshotDir(app.DataDir(), taskRecord.GetString("task_id"), contentHash)
	return OpenTaskDir(dir, contentHash)
}

func OpenTaskDir(dir, contentHash string) (*taskpack.Task, error) {
	task := &taskpack.Task{Dir: dir, ContentHash: contentHash}
	if _, err := toml.DecodeFile(filepath.Join(dir, taskpack.DefinitionFile), &task.Definition); err != nil {
		return nil, fmt.Errorf("task snapshot %s: %w", filepath.Base(dir), err)
	}
	return task, nil
}

func (m *Material) Solution() []byte {
	raw, _ := os.ReadFile(filepath.Join(m.Task.Dir, taskpack.SolutionFile))
	return raw
}

func (m *Material) Hidden() ([]taskpack.HiddenFile, error) {
	return taskpack.ReadHidden(filepath.Join(m.Task.Dir, taskpack.HiddenDir))
}

func (m *Material) Origin(ctx context.Context, app core.App) (*Origin, error) {
	if m.AssignmentTask.GetString("bundle") != "" && m.AssignmentTask.GetString("root_commit") != "" {
		raw, err := readRecordFile(app, m.AssignmentTask, "bundle", maxTrajectoryBytes)
		if err != nil {
			return nil, err
		}
		file, err := os.CreateTemp("", "agentmark-bundle-")
		if err != nil {
			return nil, err
		}
		defer os.Remove(file.Name())
		if _, err := file.Write(raw); err != nil {
			file.Close()
			return nil, err
		}
		if err := file.Close(); err != nil {
			return nil, err
		}
		return OriginFromBundle(ctx, file.Name(), m.AssignmentTask.GetString("root_commit"))
	}
	return OriginFromDir(ctx, filepath.Join(m.Task.Dir, taskpack.RepoDir))
}

func readRecordFile(app core.App, record *core.Record, field string, limit int64) ([]byte, error) {
	name := record.GetString(field)
	if name == "" {
		return nil, nil
	}
	fsys, err := app.NewFilesystem()
	if err != nil {
		return nil, err
	}
	defer fsys.Close()
	reader, err := fsys.GetReader(record.BaseFilesPath() + "/" + name)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(io.LimitReader(reader, limit))
}

func decodeTrajectory(raw []byte) (*model.Trajectory, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var reader io.Reader = bytes.NewReader(raw)
	if len(raw) > 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, err := gzip.NewReader(reader)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		reader = io.LimitReader(gz, maxTrajectoryBytes)
	}
	var trajectory model.Trajectory
	if err := json.NewDecoder(reader).Decode(&trajectory); err != nil {
		return nil, fmt.Errorf("trajectory: %w", err)
	}
	return &trajectory, nil
}

func TaskRecordLimits(taskRecord *core.Record) taskpack.SandboxLimits {
	var limits taskpack.SandboxLimits
	_ = taskRecord.UnmarshalJSONField(taskpack.SandboxKey, &limits)
	return limits.OrDefaults(taskpack.DefaultSandboxLimits)
}
