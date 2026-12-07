package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

const (
	defaultWorkersTests  = 2
	defaultWorkersJudge  = 4
	defaultRetentionDays = 30
)

func init() {
	m.Register(seedSettings, func(app core.App) error { return nil })
}

func seedSettings(app core.App) error {
	collection, err := app.FindCollectionByNameOrId("settings")
	if err != nil {
		return err
	}
	existing, err := app.CountRecords(collection)
	if err != nil || existing > 0 {
		return err
	}
	row := core.NewRecord(collection)
	row.Set("workers_tests", defaultWorkersTests)
	row.Set("workers_judge", defaultWorkersJudge)
	row.Set("default_retention_days", defaultRetentionDays)
	row.Set("model_epoch", "1")
	return app.Save(row)
}
