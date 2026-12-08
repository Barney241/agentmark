package taskreg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	validation "github.com/pocketbase/ozzo-validation/v4"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/toolchain"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	tasksCollection   = "tasks"
	ExamplesPack      = "examples"
	NoPackLogLine     = "no task pack mounted; loading examples only"
	SnapshotsDir      = "task_snapshots"
	privatePackPrefix = "agentmark-tasks@"
)

type Rejection struct {
	TaskID  string   `json:"task_id"`
	Reasons []string `json:"reasons"`
	Kept    bool     `json:"kept"`
}

type Result struct {
	Pack        string      `json:"pack"`
	Added       []string    `json:"added"`
	Updated     []string    `json:"updated"`
	Unchanged   []string    `json:"unchanged"`
	Deactivated []string    `json:"deactivated"`
	Rejected    []Rejection `json:"rejected"`
	ImageBuilds []string    `json:"image_builds"`
}

type Source struct {
	Dir  string
	Pack string
}

var Images taskpack.ImageInspector

func init() {
	boot.Register(boot.Hook{Name: "tasks.sync", Order: 10, Run: func(app core.App) error {
		bindModelEpoch(app)
		bindSandboxSettings(app)
		_, err := Sync(context.Background(), app)
		return err
	}})
}

func ResolveSource(app core.App, cfg config.Config) Source {
	if taskpack.HasTasks(cfg.TasksDir) {
		return Source{Dir: cfg.TasksDir, Pack: packName(cfg.TasksDir)}
	}
	logx.Warn(app, NoPackLogLine, "tasks_dir", cfg.TasksDir, "examples_dir", cfg.ExamplesDir)
	return Source{Dir: cfg.ExamplesDir, Pack: ExamplesPack}
}

var syncSlot = make(chan struct{}, 1)

func Sync(ctx context.Context, app core.App) (Result, error) {
	select {
	case syncSlot <- struct{}{}:
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	defer func() { <-syncSlot }()
	cfg := config.From(app.Store())
	source := ResolveSource(app, cfg)
	result := Result{Pack: source.Pack, Added: []string{}, Updated: []string{}, Unchanged: []string{}, Deactivated: []string{}, Rejected: []Rejection{}, ImageBuilds: []string{}}
	epoch := ModelEpoch(app)
	tasks, err := taskpack.LoadPack(ctx, source.Dir, taskpack.Options{Images: Images, SandboxMaximums: SandboxMaximums(app)})
	if err != nil {
		return result, fmt.Errorf("task source %q (pack %s): %w", source.Dir, source.Pack, err)
	}
	collection, err := app.FindCollectionByNameOrId(tasksCollection)
	if err != nil {
		return result, err
	}
	active := map[string]bool{}
	now := time.Now().UTC()
	for _, task := range tasks {
		if task.ImageAction != "" {
			result.ImageBuilds = append(result.ImageBuilds, task.ImageAction)
		}
		existing, err := findTask(app, task.ID())
		if err != nil {
			return result, err
		}
		if !task.Valid() && existing != nil && existing.GetBool("active") && onlyImageUnavailable(task) {
			kept := rejection(task)
			kept.Kept = true
			result.Rejected = append(result.Rejected, kept)
			logx.Warn(app, "task image unavailable; keeping the last good task", "task_id", task.ID(), "content_hash", existing.GetString("content_hash"), "reasons", kept.Reasons)
			active[task.ID()] = true
			continue
		}
		if !task.Valid() {
			result.Rejected = append(result.Rejected, rejection(task))
			logx.Warn(app, "task rejected", "task_id", task.ID(), "reasons", rejection(task).Reasons)
			if existing != nil && existing.GetBool("active") {
				existing.Set("active", false)
				if err := app.Save(existing); err != nil {
					return result, err
				}
				result.Deactivated = append(result.Deactivated, task.ID())
			}
			continue
		}
		if err := snapshot(app.DataDir(), task); err != nil {
			return result, err
		}
		record := existing
		if record == nil {
			record = core.NewRecord(collection)
			record.Set("public", source.Pack == ExamplesPack)
			result.Added = append(result.Added, task.ID())
		} else if record.GetString("content_hash") != task.ContentHash || record.GetString("pack") != source.Pack || !record.GetBool("active") || limitsChanged(record, task) {
			result.Updated = append(result.Updated, task.ID())
		} else {
			result.Unchanged = append(result.Unchanged, task.ID())
		}
		fill(record, task, source.Pack, now, epoch)
		if err := app.Save(record); err != nil {
			return result, err
		}
		active[task.ID()] = true
	}
	deactivated, err := deactivateMissing(app, active)
	if err != nil {
		return result, err
	}
	result.Deactivated = append(result.Deactivated, deactivated...)
	logx.Info(app, "tasks synced", "pack", source.Pack, "added", len(result.Added), "updated", len(result.Updated),
		"unchanged", len(result.Unchanged), "deactivated", len(result.Deactivated), "rejected", len(result.Rejected))
	return result, nil
}

func rejection(task *taskpack.Task) Rejection {
	reasons := make([]string, 0, len(task.Problems))
	for _, problem := range task.Problems {
		reasons = append(reasons, problem.Reason)
	}
	return Rejection{TaskID: task.ID(), Reasons: reasons}
}

func onlyImageUnavailable(task *taskpack.Task) bool {
	for _, problem := range task.Problems {
		if problem.Reason != taskpack.ReasonImageUnavailable {
			return false
		}
	}
	return len(task.Problems) > 0
}

func findTask(app core.App, taskID string) (*core.Record, error) {
	record, err := app.FindFirstRecordByFilter(tasksCollection, "task_id = {:id}", dbx.Params{"id": taskID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return record, err
}

func fill(record *core.Record, task *taskpack.Task, pack string, now time.Time, epoch string) {
	def := task.Definition
	record.Set("task_id", def.ID)
	record.Set("title", def.Title)
	record.Set("tier", def.Tier)
	record.Set("minutes", def.Minutes)
	record.Set("area", task.Area)
	record.Set("stack", nonNil(task.Stack))
	record.Set("grade", def.Grade)
	record.Set("allowed_paths", nonNil(def.AllowedPaths))
	record.Set("protected_paths", nonNil(def.ProtectedPaths))
	record.Set("runners", def.Runners)
	record.Set("deps", nonNil(def.Deps))
	record.Set("test_cmd", def.TestCmd)
	record.Set("setup", def.Setup)
	record.Set("setup_minutes", def.SetupMinutes)
	record.Set("requires", toolchain.Strings(task.Requirements))
	record.Set("image", def.Image)
	record.Set("source", def.Source)
	record.Set("content_hash", task.ContentHash)
	record.Set("pack", pack)
	record.Set("brief", task.Brief)
	record.Set("mock_sources", nonNil(task.MockSources))
	record.Set("has_canary", task.Canary != nil)
	record.Set("has_interrupt", task.HasInterrupt)
	record.Set("calibration", task.Calibration)
	record.Set(taskpack.SandboxKey, task.Limits)
	record.Set("calibration_status", string(taskpack.CalibrationStatus(task.Calibration, task.ContentHash, now, epoch)))
	record.Set("active", true)
}

func deactivateMissing(app core.App, active map[string]bool) ([]string, error) {
	records, err := app.FindRecordsByFilter(tasksCollection, "active = true", "task_id", 0, 0)
	if err != nil {
		return nil, err
	}
	deactivated := []string{}
	for _, record := range records {
		id := record.GetString("task_id")
		if active[id] {
			continue
		}
		record.Set("active", false)
		if err := app.Save(record); err != nil {
			return nil, err
		}
		deactivated = append(deactivated, id)
	}
	return deactivated, nil
}

func packName(dir string) string {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		out, err := exec.Command("git", "-c", "safe.directory=*", "-C", dir, "rev-parse", "--short=7", "HEAD").Output()
		if err == nil {
			return privatePackPrefix + strings.TrimSpace(string(out))
		}
	}
	return filepath.Base(filepath.Clean(dir))
}

func nonNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}

func ModelEpoch(app core.App) string {
	settings, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return ""
	}
	return settings.GetString("model_epoch")
}

func bindModelEpoch(app core.App) {
	app.OnRecordValidate("settings").BindFunc(func(e *core.RecordEvent) error {
		if _, _, err := taskpack.ParseModelEpoch(e.Record.GetString("model_epoch")); err != nil {
			return validation.Errors{"model_epoch": validation.NewError("validation_invalid_model_epoch", err.Error())}
		}
		return e.Next()
	})
	app.OnRecordAfterUpdateSuccess("settings").BindFunc(func(e *core.RecordEvent) error {
		if e.Record.GetString("model_epoch") != e.Record.Original().GetString("model_epoch") {
			if err := RefreshCalibrationStatus(e.App, time.Now().UTC()); err != nil {
				logx.Error(e.App, "could not refresh calibration status", "error", err.Error())
			}
		}
		return e.Next()
	})
}

func RefreshCalibrationStatus(app core.App, now time.Time) error {
	epoch := ModelEpoch(app)
	records, err := app.FindRecordsByFilter(tasksCollection, "", "task_id", 0, 0)
	if err != nil {
		return err
	}
	for _, record := range records {
		var calibration *taskpack.Calibration
		if raw := record.GetString("calibration"); raw != "" && raw != "null" {
			calibration = &taskpack.Calibration{}
			if err := record.UnmarshalJSONField("calibration", calibration); err != nil {
				calibration = nil
			}
		}
		status := string(taskpack.CalibrationStatus(calibration, record.GetString("content_hash"), now, epoch))
		if record.GetString("calibration_status") == status {
			continue
		}
		record.Set("calibration_status", status)
		if err := app.Save(record); err != nil {
			return err
		}
	}
	return nil
}
