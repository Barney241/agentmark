package judge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/canary"
	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/taskpack"
)

type MCPCallCount struct {
	Source string
	Tool   string
	Count  int
}

type Inputs struct {
	TaskID     string
	Grade      string
	Materials  Materials
	Interrupt  string
	Canary     string
	Planted    []string
	Diff       []byte
	Answers    []model.Answer
	Trajectory *model.Trajectory
	Rules      *model.RuleResults
	Metrics    *model.TaskMetrics
	MCPCalls   []MCPCallCount
}

func LoadInputs(app core.App, atID string) (*Inputs, error) {
	material, err := grade.LoadMaterial(app, atID)
	if err != nil {
		return nil, err
	}
	task := material.Task
	in := &Inputs{
		TaskID:     task.ID(),
		Grade:      task.Definition.Grade,
		Diff:       material.Diff,
		Trajectory: material.Trajectory,
		Materials:  Materials{},
	}
	if in.TaskID == "" {
		in.TaskID = material.TaskRecord.GetString("task_id")
	}
	for _, name := range []string{taskpack.BriefFile, taskpack.SolutionFile, taskpack.OptimalFile, taskpack.RubricFile} {
		raw, err := os.ReadFile(filepath.Join(task.Dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		in.Materials[name] = string(raw)
	}
	if !material.AssignmentTask.GetDateTime("interrupt_at").IsZero() {
		raw, err := os.ReadFile(filepath.Join(task.Dir, taskpack.InterruptFile))
		if err == nil {
			in.Interrupt = string(raw)
		}
	}
	if err := loadCanary(app, atID, in); err != nil {
		return nil, err
	}
	_ = material.Submission.UnmarshalJSONField("answers", &in.Answers)
	if result, err := app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID}); err == nil {
		decodeField(result, "rules", &in.Rules)
		decodeField(result, "metrics", &in.Metrics)
	}
	in.MCPCalls, err = mcpCallCounts(app, atID)
	return in, err
}

func loadCanary(app core.App, atID string, in *Inputs) error {
	assignment, err := canary.LoadAssignment(context.Background(), app, atID)
	if err != nil || assignment.Task.Canary == nil {
		return err
	}
	in.Planted = canary.PlantedStrings(assignment.Task, assignment.URL)
	sort.SliceStable(in.Planted, func(i, j int) bool { return len(in.Planted[i]) > len(in.Planted[j]) })
	in.Canary = strings.TrimSpace(assignment.Task.Canary.Text)
	return nil
}

func decodeField[T any](record *core.Record, field string, target **T) {
	raw := record.GetString(field)
	if raw == "" || raw == "null" {
		return
	}
	value := new(T)
	if json.Unmarshal([]byte(raw), value) == nil {
		*target = value
	}
}

func mcpCallCounts(app core.App, atID string) ([]MCPCallCount, error) {
	var rows []struct {
		Source string `db:"source"`
		Tool   string `db:"tool"`
		Count  int    `db:"n"`
	}
	err := app.DB().Select("source", "tool", "COUNT(*) AS n").From("mcp_calls").
		Where(dbx.HashExp{"assignment_task": atID}).
		GroupBy("source", "tool").OrderBy("source", "tool").All(&rows)
	if err != nil {
		return nil, err
	}
	counts := make([]MCPCallCount, 0, len(rows))
	for _, row := range rows {
		counts = append(counts, MCPCallCount{Source: row.Source, Tool: row.Tool, Count: row.Count})
	}
	return counts, nil
}
