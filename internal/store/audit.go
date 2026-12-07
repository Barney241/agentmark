package store

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/routes"
)

type AuditEntry struct {
	Action string
	Target string
	Before map[string]any
	After  map[string]any
	Reason string
	IPHash string
}

func Audit(app core.App, e *core.RequestEvent, entry AuditEntry) error {
	collection, err := app.FindCollectionByNameOrId("audit_log")
	if err != nil {
		return err
	}
	row := core.NewRecord(collection)
	if e != nil {
		actor, _ := e.Get(routes.ActorKey).(string)
		adminSession, _ := e.Get(routes.AdminSessionKey).(string)
		row.Set("actor", actor)
		row.Set("admin_session", adminSession)
	}
	row.Set("action", entry.Action)
	row.Set("target", entry.Target)
	row.Set("before", entry.Before)
	row.Set("after", entry.After)
	row.Set("reason", entry.Reason)
	row.Set("ip_hash", entry.IPHash)
	return app.Save(row)
}
