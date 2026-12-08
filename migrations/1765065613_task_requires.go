package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

const taskRequiresField = "requires"

func init() {
	m.Register(addTaskRequires, removeTaskRequires)
}

func addTaskRequires(app core.App) error {
	collection, err := app.FindCollectionByNameOrId(tasksCollectionName)
	if err != nil {
		return err
	}
	if collection.Fields.GetByName(taskRequiresField) == nil {
		collection.Fields.Add(jsonField(taskRequiresField))
	}
	return app.Save(collection)
}

func removeTaskRequires(app core.App) error {
	collection, err := app.FindCollectionByNameOrId(tasksCollectionName)
	if err != nil {
		return nil
	}
	collection.Fields.RemoveByName(taskRequiresField)
	return app.Save(collection)
}
