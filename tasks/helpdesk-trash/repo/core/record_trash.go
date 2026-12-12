package core

import (
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/tools/types"
)

const FieldNameTrashed = "trashed"

func IsTrashEnabled(app App, collection *Collection) bool {
	if collection == nil || !collection.IsBase() {
		return false
	}

	if _, ok := collection.Fields.GetByName(FieldNameTrashed).(*DateField); !ok {
		return false
	}

	for _, ref := range app.Settings().Trash.Collections {
		if ref == collection.Name || ref == collection.Id {
			return true
		}
	}

	return false
}

func IsTrashed(record *Record) bool {
	return !record.GetDateTime(FieldNameTrashed).IsZero()
}

func (app *BaseApp) PurgeExpiredTrash() error {
	retentionDays := app.Settings().Trash.RetentionDays
	if retentionDays <= 0 {
		return nil
	}

	cutoff, err := types.ParseDateTime(time.Now().AddDate(0, 0, -retentionDays))
	if err != nil {
		return err
	}

	for _, ref := range app.Settings().Trash.Collections {
		collection, err := app.FindCollectionByNameOrId(ref)
		if err != nil || !IsTrashEnabled(app, collection) {
			continue
		}

		expired := []*Record{}

		err = app.RecordQuery(collection).
			AndWhere(dbx.NewExp("[[" + FieldNameTrashed + "]] != ''")).
			AndWhere(dbx.NewExp("[["+FieldNameTrashed+"]] < {:cutoff}", dbx.Params{"cutoff": cutoff})).
			All(&expired)
		if err != nil {
			return err
		}

		for _, record := range expired {
			if err := app.Delete(record); err != nil {
				return err
			}
		}
	}

	return nil
}

func (app *BaseApp) registerTrashHooks() {
	app.Cron().Add("__pbTrashPurge__", "0 * * * *", func() {
		if err := app.PurgeExpiredTrash(); err != nil {
			app.Logger().Warn("Failed to purge expired trash", "error", err)
		}
	})
}
