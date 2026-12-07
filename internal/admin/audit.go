package admin

import (
	"net/http"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	AuditPath     = "/api/am/admin/audit"
	auditPageSize = 100
)

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: AuditPath, Handle: listAudit})
}

type AuditRow struct {
	ID           string `json:"id"`
	Created      string `json:"created"`
	Actor        string `json:"actor"`
	AdminSession string `json:"admin_session"`
	Action       string `json:"action"`
	Target       string `json:"target"`
	Before       any    `json:"before"`
	After        any    `json:"after"`
	Reason       string `json:"reason"`
	IPHash       string `json:"ip_hash"`
}

func listAudit(e *core.RequestEvent) error {
	query := e.Request.URL.Query()
	var filters []string
	params := dbx.Params{}
	if target := strings.TrimSpace(query.Get("target")); target != "" {
		filters = append(filters, "target = {:target}")
		params["target"] = target
	}
	if action := strings.TrimSpace(query.Get("action")); action != "" {
		filters = append(filters, "action = {:action}")
		params["action"] = action
	}
	if before := strings.TrimSpace(query.Get("before")); before != "" {
		filters = append(filters, "created < {:before}")
		params["before"] = before
	}
	records, err := e.App.FindRecordsByFilter("audit_log", strings.Join(filters, " && "), "-created,-id", auditPageSize, 0, params)
	if err != nil {
		return e.InternalServerError("", err)
	}
	rows := make([]AuditRow, 0, len(records))
	for _, record := range records {
		rows = append(rows, AuditRow{
			ID:           record.Id,
			Created:      record.GetDateTime("created").String(),
			Actor:        record.GetString("actor"),
			AdminSession: record.GetString("admin_session"),
			Action:       record.GetString("action"),
			Target:       record.GetString("target"),
			Before:       record.Get("before"),
			After:        record.Get("after"),
			Reason:       record.GetString("reason"),
			IPHash:       record.GetString("ip_hash"),
		})
	}
	return e.JSON(http.StatusOK, map[string]any{"audit": rows})
}
