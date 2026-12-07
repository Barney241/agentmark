package live

import (
	"errors"
	"math"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/score"
)

const (
	FieldLiveCost     = "live_cost_usd"
	FieldActiveAgents = "active_agents"
)

type runTotals struct {
	costUSD      float64
	activeAgents int
}

func RefreshBoard(app core.App, runID string) error {
	return app.RunInTransaction(func(tx core.App) error {
		return refreshBoardRow(tx, runID)
	})
}

func refreshBoardRow(app core.App, runID string) error {
	run, err := app.FindRecordById("runs", runID)
	if err != nil {
		return err
	}
	if run.GetString("status") != string(model.RunRunning) {
		return clearLiveFields(app, runID)
	}
	participant, err := app.FindRecordById("participants", run.GetString("participant"))
	if err != nil {
		return err
	}
	if participant.GetBool("deleted") {
		return nil
	}
	totals, err := liveTotals(app, runID)
	if err != nil {
		return err
	}
	return upsertBoardRow(app, run, participant, totals)
}

func liveTotals(app core.App, runID string) (runTotals, error) {
	rows, err := app.FindRecordsByFilter("live_metrics", "assignment_task.run = {:r}", "", 0, 0, dbx.Params{"r": runID})
	if err != nil {
		return runTotals{}, err
	}
	var totals runTotals
	for _, row := range rows {
		totals.costUSD += row.GetFloat("cost_usd")
		totals.activeAgents += row.GetInt("active_agents")
	}
	totals.costUSD = math.Round(totals.costUSD*100) / 100
	return totals, nil
}

func upsertBoardRow(app core.App, run, participant *core.Record, totals runTotals) error {
	row, err := score.BoardRowOf(app, run.Id)
	if err != nil {
		return err
	}
	if row != nil {
		return saveLiveFields(app, row, totals)
	}
	collection, err := app.FindCollectionByNameOrId("board_rows")
	if err != nil {
		return err
	}
	row = core.NewRecord(collection)
	row.Set("session", run.GetString("session"))
	row.Set("run", run.Id)
	row.Set("display_name", participant.GetString("display_name"))
	createErr := saveLiveFields(app, row, totals)
	if createErr == nil {
		return nil
	}
	existing, findErr := score.BoardRowOf(app, run.Id)
	if findErr != nil || existing == nil {
		return errors.Join(createErr, findErr)
	}
	return saveLiveFields(app, existing, totals)
}

func clearLiveFields(app core.App, runID string) error {
	row, err := score.BoardRowOf(app, runID)
	if err != nil || row == nil {
		return err
	}
	if row.GetFloat(FieldLiveCost) == 0 && row.GetInt(FieldActiveAgents) == 0 {
		return nil
	}
	return saveLiveFields(app, row, runTotals{})
}

func saveLiveFields(app core.App, row *core.Record, totals runTotals) error {
	row.Set(FieldLiveCost, totals.costUSD)
	row.Set(FieldActiveAgents, totals.activeAgents)
	return app.Save(row)
}
