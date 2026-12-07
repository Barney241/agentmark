package grade

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/flagprov"
	"github.com/Barney241/agentmark/internal/worker"
)

func init() {
	flagprov.Register(flagprov.Provider{Kind: model.FlagTamper, Dismissed: tamperDismissed})
}

func tamperDismissed(_ context.Context, app core.App, flag *core.Record) error {
	return worker.Restart(app, flag.GetString("assignment_task"))
}

func FindFlag(app core.App, atID string, kind model.FlagKind) (*core.Record, error) {
	flag, err := app.FindFirstRecordByFilter("flags", "assignment_task = {:at} && kind = {:kind}", dbx.Params{"at": atID, "kind": string(kind)})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return flag, err
}

func tamperEvidenceLines(evidence []model.TamperEvidence) []string {
	lines := make([]string, 0, len(evidence))
	for _, item := range evidence {
		line := item.Kind + ": " + item.Detail
		if item.Path != "" {
			line = item.Kind + " " + item.Path + ": " + item.Detail
		}
		lines = append(lines, line)
	}
	return lines
}

func SyncTamperFlag(app core.App, atID string, evidence []model.TamperEvidence) error {
	flag, err := FindFlag(app, atID, model.FlagTamper)
	if err != nil {
		return err
	}
	if len(evidence) == 0 {
		if flag != nil && model.FlagStatus(flag.GetString("status")) == model.FlagSuspected {
			return app.Delete(flag)
		}
		return nil
	}
	if flag == nil {
		collection, err := app.FindCollectionByNameOrId("flags")
		if err != nil {
			return err
		}
		flag = core.NewRecord(collection)
		flag.Set("assignment_task", atID)
		flag.Set("kind", string(model.FlagTamper))
		flag.Set("status", string(model.FlagSuspected))
		flag.Set("refs", []string{})
	}
	flag.Set("evidence", tamperEvidenceLines(evidence))
	return app.Save(flag)
}

func ConfirmTamperFlag(app core.App, atID string, refs []string) (bool, error) {
	flag, err := FindFlag(app, atID, model.FlagTamper)
	if err != nil || flag == nil {
		return false, err
	}
	switch model.FlagStatus(flag.GetString("status")) {
	case model.FlagConfirmed:
		return true, nil
	case model.FlagDismissed:
		return false, nil
	}
	flag.Set("status", string(model.FlagConfirmed))
	flag.Set("refs", refs)
	flag.Set("confirmed_at", time.Now().UTC())
	return true, app.Save(flag)
}
