package websession

import (
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/score"
)

const (
	SweepCronID    = "agentmark.websession.sweep"
	SweepSchedule  = "*/10 * * * *"
	cleanupBootOrd = 65
)

var webCollections = []string{sessionCollection, signinCollection, pairingCollection}

func init() {
	boot.Register(boot.Hook{Name: "websession.cleanup", Order: cleanupBootOrd, Run: bindCleanup})
}

func bindCleanup(app core.App) error {
	app.OnRecordAfterUpdateSuccess("participants").Bind(afterUpdate("agentmark.websession.participant_deleted", func(e *core.RecordEvent) {
		if e.Record.GetBool("deleted") {
			report(app, ForgetParticipant(app, e.Record.Id))
		}
	}))
	app.OnRecordAfterUpdateSuccess("devices").Bind(afterUpdate("agentmark.websession.device_revoked", func(e *core.RecordEvent) {
		if e.Record.GetBool("revoked") {
			report(app, forgetWhere(app, "device", e.Record.Id))
		}
	}))
	return app.Cron().Add(SweepCronID, SweepSchedule, func() {
		report(app, Sweep(app, now()))
	})
}

func afterUpdate(id string, react func(*core.RecordEvent)) *hook.Handler[*core.RecordEvent] {
	return &hook.Handler[*core.RecordEvent]{Id: id, Func: func(e *core.RecordEvent) error {
		err := e.Next()
		react(e)
		return err
	}}
}

func report(app core.App, err error) {
	if err != nil {
		logx.Warn(app, "web session cleanup failed", "error", err.Error())
	}
}

func ForgetParticipant(app core.App, participantID string) error {
	return forgetWhere(app, "participant", participantID)
}

func EndAllSessions(app core.App, participantID string) (int, error) {
	active, err := app.CountRecords(sessionCollection, dbx.NewExp("participant = {:p} AND revoked = FALSE AND expires > {:now}",
		dbx.Params{"p": participantID, "now": dbTime(now())}))
	if err != nil {
		return 0, err
	}
	return int(active), ForgetParticipant(app, participantID)
}

func forgetWhere(app core.App, column, id string) error {
	return app.RunInTransaction(func(tx core.App) error {
		for _, collection := range webCollections {
			if _, err := tx.DB().Delete(collection, dbx.HashExp{column: id}).Execute(); err != nil {
				return err
			}
		}
		return dropOrphanPairCodes(tx)
	})
}

func Sweep(app core.App, at time.Time) error {
	stamp := dbTime(at)
	staleBound := dbTime(at.Add(-PairingRedeemWindow))
	return app.RunInTransaction(func(tx core.App) error {
		deletions := []struct {
			collection string
			where      dbx.Expression
		}{
			{signinCollection, dbx.NewExp("used = TRUE OR expires <= {:at}", dbx.Params{"at": stamp})},
			{pairCodeCollection, dbx.NewExp("expires <= {:at}", dbx.Params{"at": stamp})},
			{pairingCollection, dbx.NewExp("expires <= {:stale} OR (COALESCE(participant, '') != '' AND bound_at <= {:stale})", dbx.Params{"stale": staleBound})},
			{sessionCollection, dbx.NewExp("revoked = TRUE OR expires <= {:at}", dbx.Params{"at": stamp})},
		}
		for _, d := range deletions {
			if _, err := tx.DB().Delete(d.collection, d.where).Execute(); err != nil {
				return err
			}
		}
		if err := dropOrphanPairCodes(tx); err != nil {
			return err
		}
		return forgetRetired(tx, at)
	})
}

func forgetRetired(app core.App, at time.Time) error {
	participants, err := app.FindRecordsByFilter("participants", "deleted = true", "", 0, 0)
	if err != nil {
		return err
	}
	retired := make([]any, 0, len(participants))
	for _, p := range participants {
		retired = append(retired, p.Id)
	}
	sessions, err := app.FindRecordsByFilter("sessions", "status = 'closed' || status = 'archived'", "", 0, 0)
	if err != nil {
		return err
	}
	for _, session := range sessions {
		if !score.RetentionPassed(app, session, at) {
			continue
		}
		members, err := app.FindRecordsByFilter("participants", "session = {:s}", "", 0, 0, dbx.Params{"s": session.Id})
		if err != nil {
			return err
		}
		for _, p := range members {
			retired = append(retired, p.Id)
		}
	}
	if len(retired) == 0 {
		return nil
	}
	for _, collection := range webCollections {
		if _, err := app.DB().Delete(collection, dbx.In("participant", retired...)).Execute(); err != nil {
			return err
		}
	}
	return dropOrphanPairCodes(app)
}

func dropOrphanPairCodes(app core.App) error {
	_, err := app.DB().NewQuery("DELETE FROM web_pair_codes WHERE pairing NOT IN (SELECT id FROM web_pairings)").Execute()
	return err
}

func dbTime(at time.Time) string {
	stamp, err := types.ParseDateTime(at.UTC())
	if err != nil {
		return at.UTC().Format(types.DefaultDateLayout)
	}
	return stamp.String()
}
