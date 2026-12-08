package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

const tasksCollectionName = "tasks"

func init() {
	m.Register(addTaskDisabled, removeTaskDisabled)
}

func addTaskDisabled(app core.App) error {
	collection, err := app.FindCollectionByNameOrId(tasksCollectionName)
	if err != nil {
		return err
	}
	collection.Fields.Add(boolean("disabled"))
	return app.Save(collection)
}

func removeTaskDisabled(app core.App) error {
	collection, err := app.FindCollectionByNameOrId(tasksCollectionName)
	if err != nil {
		return nil
	}
	collection.Fields.RemoveByName("disabled")
	return app.Save(collection)
}
