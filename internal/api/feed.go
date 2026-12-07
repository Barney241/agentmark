package api

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
)

func Feed(app core.App, sessionID string, kind model.FeedKind, displayName, taskID, message string) error {
	collection, err := app.FindCollectionByNameOrId("feed_events")
	if err != nil {
		return err
	}
	event := core.NewRecord(collection)
	event.Set("session", sessionID)
	event.Set("kind", string(kind))
	event.Set("display_name", displayName)
	event.Set("task_id", taskID)
	event.Set("message", message)
	return app.Save(event)
}
