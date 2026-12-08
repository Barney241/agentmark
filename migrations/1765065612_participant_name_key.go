package migrations

import (
	"strings"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

const (
	participantsCollectionName = "participants"
	participantEmailIndex      = "idx_participants_session_email"
	participantNameKeyIndex    = "idx_participants_session_name_key"
	participantNameKeyField    = "name_key"
)

func init() {
	m.Register(addParticipantNameKey, removeParticipantNameKey)
}

func addParticipantNameKey(app core.App) error {
	collection, err := app.FindCollectionByNameOrId(participantsCollectionName)
	if err != nil {
		return err
	}
	setEmailRequired(collection, false)
	collection.RemoveIndex(participantEmailIndex)
	collection.AddIndex(participantEmailIndex, true, "session, email", "email != ''")
	if collection.Fields.GetByName(participantNameKeyField) == nil {
		collection.Fields.Add(text(participantNameKeyField))
	}
	collection.AddIndex(participantNameKeyIndex, true, "session, name_key", "name_key != '' AND deleted = FALSE")
	if err := app.Save(collection); err != nil {
		return err
	}
	return backfillNameKeys(app)
}

func setEmailRequired(collection *core.Collection, required bool) {
	if email, ok := collection.Fields.GetByName("email").(*core.TextField); ok {
		email.Required = required
	}
}

func backfillNameKeys(app core.App) error {
	participants, err := app.FindRecordsByFilter(participantsCollectionName, "name_key = ''", "created", 0, 0)
	if err != nil {
		return err
	}
	taken := map[string]bool{}
	for _, participant := range participants {
		key := legacyNameKey(participant.GetString("display_name"))
		if key == "" {
			continue
		}
		scoped := participant.GetString("session") + "/" + key
		live := !participant.GetBool("deleted")
		if live && (taken[scoped] || nameKeyInUse(app, participant.GetString("session"), key)) {
			continue
		}
		if live {
			taken[scoped] = true
		}
		participant.Set(participantNameKeyField, key)
		if err := app.SaveNoValidate(participant); err != nil {
			return err
		}
	}
	return nil
}

func legacyNameKey(displayName string) string {
	return strings.ToLower(strings.Join(strings.Fields(displayName), " "))
}

func nameKeyInUse(app core.App, sessionID, key string) bool {
	_, err := app.FindFirstRecordByFilter(participantsCollectionName, "session = {:s} && name_key = {:k} && deleted = false",
		map[string]any{"s": sessionID, "k": key})
	return err == nil
}

func removeParticipantNameKey(app core.App) error {
	collection, err := app.FindCollectionByNameOrId(participantsCollectionName)
	if err != nil {
		return nil
	}
	collection.RemoveIndex(participantNameKeyIndex)
	collection.Fields.RemoveByName(participantNameKeyField)
	collection.RemoveIndex(participantEmailIndex)
	collection.AddIndex(participantEmailIndex, true, "session, email", "")
	setEmailRequired(collection, true)
	return app.Save(collection)
}
