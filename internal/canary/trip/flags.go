package trip

import (
	"context"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/flagprov"
)

const hitsListLimit = 500

type HitView struct {
	ID               string    `json:"id"`
	AssignmentTaskID string    `json:"assignment_task_id"`
	DisplayName      string    `json:"display_name"`
	TaskID           string    `json:"task_id"`
	Path             string    `json:"path"`
	Method           string    `json:"method"`
	UA               string    `json:"ua"`
	IPHash           string    `json:"ip_hash"`
	At               time.Time `json:"at"`
	InWindow         bool      `json:"in_window"`
}

func init() {
	flagprov.Register(flagprov.Provider{Kind: model.FlagCanary, Extras: hitExtras, Dismissed: dismissed})
}

func canaryFlag(app core.App, assignmentID string) (*core.Record, error) {
	return optional(app.FindFirstRecordByFilter("flags", "assignment_task = {:a} && kind = {:k}", dbx.Params{"a": assignmentID, "k": string(model.FlagCanary)}))
}

func upsertFlag(tx core.App, assignmentID string, flag *core.Record, evidence []string) error {
	if flag != nil && flag.GetString("status") == string(model.FlagDismissed) {
		return nil
	}
	if flag == nil {
		collection, err := tx.FindCollectionByNameOrId("flags")
		if err != nil {
			return err
		}
		flag = core.NewRecord(collection)
		flag.Set("assignment_task", assignmentID)
		flag.Set("kind", string(model.FlagCanary))
		flag.Set("status", string(model.FlagConfirmed))
		flag.Set("confirmed_at", api.Clock().UTC())
	}
	refs := []string{}
	for _, item := range evidence {
		for _, ref := range refPattern.FindAllString(item, -1) {
			refs = appendUnique(refs, ref)
		}
	}
	flag.Set("refs", refs)
	flag.Set("evidence", evidence)
	return tx.Save(flag)
}

func dismissed(ctx context.Context, app core.App, flag *core.Record) error {
	_, err := Evaluate(ctx, app, flag.GetString("assignment_task"), nil)
	return err
}

func hitExtras(_ context.Context, app core.App, filter flagprov.Filter) (map[string]any, error) {
	if filter.Kind != "" && filter.Kind != model.FlagCanary {
		return map[string]any{"canary_hits": []HitView{}}, nil
	}
	clause, params := "", dbx.Params{}
	if filter.Session != "" {
		clause = "assignment_task.run.session = {:session}"
		params["session"] = filter.Session
	}
	hits, err := app.FindRecordsByFilter("canary_hits", clause, "-at", hitsListLimit, 0, params)
	if err != nil {
		return nil, err
	}
	if errs := app.ExpandRecords(hits, []string{"assignment_task.run.participant", "assignment_task.task"}, nil); len(errs) > 0 {
		for _, expandErr := range errs {
			return nil, expandErr
		}
	}
	views := make([]HitView, 0, len(hits))
	for _, hit := range hits {
		views = append(views, hitView(hit))
	}
	return map[string]any{"canary_hits": views}, nil
}

func hitView(hit *core.Record) HitView {
	view := HitView{
		ID: hit.Id, AssignmentTaskID: hit.GetString("assignment_task"), Path: hit.GetString("path"),
		Method: hit.GetString("method"), UA: hit.GetString("ua"), IPHash: hit.GetString("ip_hash"),
		At: hit.GetDateTime("at").Time(),
	}
	assignment := hit.ExpandedOne("assignment_task")
	if assignment == nil {
		return view
	}
	if task := assignment.ExpandedOne("task"); task != nil {
		view.TaskID = task.GetString("task_id")
	}
	if run := assignment.ExpandedOne("run"); run != nil {
		view.InWindow = runWindow(run).contains(view.At)
		if participant := run.ExpandedOne("participant"); participant != nil {
			view.DisplayName = participant.GetString("display_name")
		}
	}
	return view
}
