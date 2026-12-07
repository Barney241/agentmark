package cost

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/internal/store"
	"github.com/Barney241/agentmark/internal/transcript"
)

const metricsStage = "metrics"

func init() {
	jobs.Register(model.JobMetrics, runMetricsJob)
}

func runMetricsJob(ctx context.Context, app core.App, job *core.Record) error {
	assignmentTask := job.GetString("assignment_task")
	if assignmentTask == "" {
		return errors.New("metrics job without assignment_task")
	}
	_, err := RecomputeAssignment(ctx, app, assignmentTask)
	return err
}

func RecomputeAssignment(ctx context.Context, app core.App, assignmentTask string) (model.TaskMetrics, error) {
	submission, err := app.FindFirstRecordByFilter("submissions", "assignment_task = {:at}", dbx.Params{"at": assignmentTask})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.TaskMetrics{}, fmt.Errorf("assignment task %s has no submission", assignmentTask)
		}
		return model.TaskMetrics{}, err
	}
	trajectory, err := loadTrajectory(ctx, app, submission)
	if err != nil {
		return model.TaskMetrics{}, err
	}
	var stats model.DiffStats
	_ = submission.UnmarshalJSONField("diff_stats", &stats)
	table, err := LoadTable(app)
	if err != nil {
		return model.TaskMetrics{}, err
	}
	metrics := Compute(trajectory, table, Inputs{LinesChanged: stats.Added + stats.Removed})
	if err := store.UpdateResult(app, assignmentTask, map[string]any{"metrics": metrics}); err != nil {
		return metrics, err
	}
	return metrics, store.SetStage(app, assignmentTask, metricsStage, model.StageDone)
}

func loadTrajectory(ctx context.Context, app core.App, submission *core.Record) (*model.Trajectory, error) {
	name := submission.GetString("trajectory")
	if name == "" {
		return &model.Trajectory{Version: model.TrajectoryVersion, Agents: []model.Agent{}, Events: []model.Event{}}, nil
	}
	filesystem, err := app.NewFilesystem()
	if err != nil {
		return nil, err
	}
	defer filesystem.Close()
	file, err := filesystem.GetReader(submission.BaseFilesPath() + "/" + name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return transcript.Read(bytes.NewReader(raw))
}
