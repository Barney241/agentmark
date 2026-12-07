package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
)

const resultsCollection = "results"

var resultOwnedFields = map[string]bool{
	"tests": true, "rules": true, "metrics": true, "canary": true, "judge": true,
	"scores": true, "override": true, "badges": true, "provisional": true,
}

func UpdateResult(app core.App, assignmentTaskID string, fields map[string]any) error {
	for name := range fields {
		if !resultOwnedFields[name] {
			return fmt.Errorf("results field %q cannot be patched; use SetStage for stage", name)
		}
	}
	return withResult(app, assignmentTaskID, func(result *core.Record) {
		for name, value := range fields {
			result.Set(name, value)
		}
	})
}

func SetStage(app core.App, assignmentTaskID, stage string, status model.StageStatus) error {
	return withResult(app, assignmentTaskID, func(result *core.Record) {
		stages := map[string]any{}
		_ = result.UnmarshalJSONField("stage", &stages)
		stages[stage] = status
		result.Set("stage", stages)
	})
}

func withResult(app core.App, assignmentTaskID string, mutate func(*core.Record)) error {
	return app.RunInTransaction(func(tx core.App) error {
		result, err := tx.FindFirstRecordByFilter(resultsCollection, "assignment_task = {:at}", dbx.Params{"at": assignmentTaskID})
		if errors.Is(err, sql.ErrNoRows) {
			collection, findErr := tx.FindCollectionByNameOrId(resultsCollection)
			if findErr != nil {
				return findErr
			}
			result = core.NewRecord(collection)
			result.Set("assignment_task", assignmentTaskID)
		} else if err != nil {
			return err
		}
		mutate(result)
		return tx.Save(result)
	})
}
