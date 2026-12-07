package flags

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/flagprov"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/store"
)

const (
	listPath       = "/api/am/admin/flags"
	dismissPath    = "/api/am/admin/flags/{id}/dismiss"
	minReasonChars = 3
	listLimit      = 500
)

type View struct {
	ID               string           `json:"id"`
	AssignmentTaskID string           `json:"assignment_task_id"`
	DisplayName      string           `json:"display_name"`
	TaskID           string           `json:"task_id"`
	Kind             model.FlagKind   `json:"kind"`
	Status           model.FlagStatus `json:"status"`
	Refs             []string         `json:"refs"`
	Evidence         []string         `json:"evidence"`
	Reason           string           `json:"reason"`
	Actor            string           `json:"actor"`
}

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: listPath, Handle: list})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: dismissPath, Handle: dismiss})
}

func list(e *core.RequestEvent) error {
	query := e.Request.URL.Query()
	filter := flagprov.Filter{
		Session: query.Get("session"),
		Kind:    model.FlagKind(query.Get("kind")),
		Status:  model.FlagStatus(query.Get("status")),
	}
	views, err := Find(e.App, filter)
	if err != nil {
		return e.InternalServerError("", err)
	}
	body := map[string]any{"flags": views, "canary_hits": []any{}}
	for _, provider := range flagprov.All() {
		if provider.Extras == nil {
			continue
		}
		extras, err := provider.Extras(e.Request.Context(), e.App, filter)
		if err != nil {
			return e.InternalServerError("", err)
		}
		for key, value := range extras {
			body[key] = value
		}
	}
	return e.JSON(http.StatusOK, body)
}

func Find(app core.App, filter flagprov.Filter) ([]View, error) {
	var clauses []string
	params := dbx.Params{}
	if filter.Session != "" {
		clauses = append(clauses, "assignment_task.run.session = {:session}")
		params["session"] = filter.Session
	}
	if filter.Kind != "" {
		clauses = append(clauses, "kind = {:kind}")
		params["kind"] = string(filter.Kind)
	}
	if filter.Status != "" {
		clauses = append(clauses, "status = {:status}")
		params["status"] = string(filter.Status)
	}
	records, err := app.FindRecordsByFilter("flags", strings.Join(clauses, " && "), "-created", listLimit, 0, params)
	if err != nil {
		return nil, err
	}
	if errs := app.ExpandRecords(records, []string{"assignment_task.run.participant", "assignment_task.task"}, nil); len(errs) > 0 {
		for _, expandErr := range errs {
			return nil, expandErr
		}
	}
	views := make([]View, 0, len(records))
	for _, record := range records {
		views = append(views, toView(record))
	}
	return views, nil
}

func toView(record *core.Record) View {
	view := View{
		ID:               record.Id,
		AssignmentTaskID: record.GetString("assignment_task"),
		Kind:             model.FlagKind(record.GetString("kind")),
		Status:           model.FlagStatus(record.GetString("status")),
		Reason:           record.GetString("reason"),
		Actor:            record.GetString("actor"),
		Refs:             []string{},
		Evidence:         []string{},
	}
	_ = record.UnmarshalJSONField("refs", &view.Refs)
	_ = record.UnmarshalJSONField("evidence", &view.Evidence)
	if assignment := record.ExpandedOne("assignment_task"); assignment != nil {
		if task := assignment.ExpandedOne("task"); task != nil {
			view.TaskID = task.GetString("task_id")
		}
		if run := assignment.ExpandedOne("run"); run != nil {
			if participant := run.ExpandedOne("participant"); participant != nil {
				view.DisplayName = participant.GetString("display_name")
			}
		}
	}
	return view
}

var (
	errUnknownFlag      = errors.New("unknown flag")
	errAlreadyDismissed = errors.New("flag already dismissed")
)

type dismissRequest struct {
	Reason string `json:"reason"`
}

func dismiss(e *core.RequestEvent) error {
	var body dismissRequest
	if err := e.BindBody(&body); err != nil || len(strings.TrimSpace(body.Reason)) < minReasonChars {
		return e.JSON(http.StatusUnprocessableEntity, map[string]string{"error": "invalid_payload", "message": "reason is required"})
	}
	actor, _ := e.Get(routes.ActorKey).(string)
	var flag *core.Record
	err := e.App.RunInTransaction(func(tx core.App) error {
		found, err := tx.FindRecordById("flags", e.Request.PathValue("id"))
		if err != nil {
			return errUnknownFlag
		}
		flag = found
		if flag.GetString("status") == string(model.FlagDismissed) {
			return errAlreadyDismissed
		}
		before := map[string]any{"status": flag.GetString("status")}
		flag.Set("status", string(model.FlagDismissed))
		flag.Set("reason", strings.TrimSpace(body.Reason))
		flag.Set("actor", actor)
		flag.Set("dismissed_at", time.Now().UTC())
		if err := tx.Save(flag); err != nil {
			return err
		}
		return store.Audit(tx, e, store.AuditEntry{
			Action: "flag.dismiss",
			Target: "flags/" + flag.Id,
			Before: before,
			After:  map[string]any{"status": flag.GetString("status")},
			Reason: body.Reason,
		})
	})
	switch {
	case errors.Is(err, errUnknownFlag):
		return e.JSON(http.StatusNotFound, map[string]string{"error": "not_found", "message": "unknown flag"})
	case errors.Is(err, errAlreadyDismissed):
		return e.JSON(http.StatusConflict, map[string]string{"error": "already_dismissed", "message": "flag is already dismissed"})
	case err != nil:
		return e.InternalServerError("", err)
	}
	if provider, ok := flagprov.Lookup(model.FlagKind(flag.GetString("kind"))); ok && provider.Dismissed != nil {
		if err := provider.Dismissed(e.Request.Context(), e.App, flag); err != nil {
			return e.InternalServerError("", err)
		}
	}
	return e.JSON(http.StatusOK, toView(flag))
}
