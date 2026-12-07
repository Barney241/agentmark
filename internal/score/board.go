package score

import (
	"slices"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
)

const boardRowsCollection = "board_rows"

var liveBoardFields = []string{"live_cost_usd", "active_agents"}

var unsetFieldValues = []string{"", "0", "[]", "null"}

func BoardRowOf(app core.App, runID string) (*core.Record, error) {
	return optional(app.FindFirstRecordByFilter(boardRowsCollection, "run = {:run}", dbx.Params{"run": runID}))
}

func upsertBoardRow(app core.App, run, session, participant *core.Record, doc ReportDoc) error {
	reportID := ""
	if doc.Status == model.ReportFinal {
		reportID = run.GetString("report")
	}
	fields := map[string]any{
		"display_name": participant.GetString("display_name"),
		"report_id":    reportID,
		"tasks":        boardTasks(doc),
		"total":        Round1(doc.Total),
		"cost_usd":     round2(doc.costUSD()),
		"badges":       doc.badges(),
		"multitask":    doc.Multitask.Multitask,
	}
	if run.GetString("status") != string(model.RunRunning) {
		if err := clearLiveFields(app, run.Id, fields); err != nil {
			return err
		}
	}
	return writeBoardFields(app, run.Id, session.Id, fields)
}

func clearLiveFields(app core.App, runID string, fields map[string]any) error {
	row, err := BoardRowOf(app, runID)
	if err != nil || row == nil {
		return err
	}
	for _, name := range liveBoardFields {
		if row.Collection().Fields.GetByName(name) != nil && !slices.Contains(unsetFieldValues, row.GetString(name)) {
			fields[name] = nil
		}
	}
	return nil
}

func writeBoardFields(app core.App, runID, sessionID string, fields map[string]any) error {
	row, err := BoardRowOf(app, runID)
	if err != nil {
		return err
	}
	if row == nil {
		collection, err := app.FindCollectionByNameOrId(boardRowsCollection)
		if err != nil {
			return err
		}
		row = core.NewRecord(collection)
		row.Set("run", runID)
		row.Set("session", sessionID)
		setFields(row, fields)
		createErr := app.Save(row)
		if createErr == nil {
			return nil
		}
		if row, err = BoardRowOf(app, runID); err != nil || row == nil {
			return createErr
		}
	}
	setFields(row, fields)
	return app.Save(row)
}

func setFields(row *core.Record, fields map[string]any) {
	for name, value := range fields {
		row.Set(name, value)
	}
}

func removeBoardRow(app core.App, runID string) error {
	row, err := BoardRowOf(app, runID)
	if err != nil || row == nil {
		return err
	}
	return app.Delete(row)
}
