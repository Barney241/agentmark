package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func liveFields() []addedField {
	return []addedField{
		{collection: "board_rows", field: number("live_cost_usd")},
		{collection: "board_rows", field: integer("active_agents")},
		{collection: "mcp_calls", field: boolean("ok")},
	}
}

func init() {
	m.Register(addLiveFields, removeLiveFields)
}

func addLiveFields(app core.App) error {
	for _, added := range liveFields() {
		collection, err := app.FindCollectionByNameOrId(added.collection)
		if err != nil {
			return err
		}
		collection.Fields.Add(added.field)
		if err := app.Save(collection); err != nil {
			return err
		}
	}
	return nil
}

func removeLiveFields(app core.App) error {
	for _, added := range liveFields() {
		collection, err := app.FindCollectionByNameOrId(added.collection)
		if err != nil {
			continue
		}
		collection.Fields.RemoveByName(added.field.GetName())
		if err := app.Save(collection); err != nil {
			return err
		}
	}
	return nil
}
