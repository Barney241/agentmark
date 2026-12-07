package migrations

import (
	"time"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

const modelEpochLayout = "2006-01-02"

func init() {
	m.Register(clearNonDateModelEpoch, func(app core.App) error { return nil })
}

func clearNonDateModelEpoch(app core.App) error {
	rows, err := app.FindAllRecords("settings")
	if err != nil {
		return err
	}
	for _, row := range rows {
		epoch := row.GetString("model_epoch")
		if epoch == "" {
			continue
		}
		if _, err := time.Parse(modelEpochLayout, epoch); err == nil {
			continue
		}
		row.Set("model_epoch", "")
		if err := app.SaveNoValidate(row); err != nil {
			return err
		}
	}
	return nil
}
