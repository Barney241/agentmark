package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

type addedField struct {
	collection string
	field      core.Field
}

func participantLoopFields() []addedField {
	return []addedField{
		{collection: "participants", field: date("device_approved_until")},
		{collection: "tasks", field: text("setup")},
		{collection: "tasks", field: integer("setup_minutes")},
		{collection: "jobs", field: jsonField("payload")},
	}
}

func init() {
	m.Register(addParticipantLoopFields, removeParticipantLoopFields)
}

func addParticipantLoopFields(app core.App) error {
	for _, added := range participantLoopFields() {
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

func removeParticipantLoopFields(app core.App) error {
	for _, added := range participantLoopFields() {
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
