package score

import (
	"context"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/internal/worker"
)

const (
	PurgeCronID          = "agentmark.purge"
	PurgeSchedule        = "17 * * * *"
	DefaultRetentionDays = 30
	purgeBootOrder       = 60
)

var assignmentDataCollections = []string{"submissions", "results", "findings", "flags", "live_metrics", "mcp_calls", "canary_hits"}

var retentionCollections = []string{"mcp_calls", "canary_hits", "live_metrics"}

func init() {
	jobs.Register(model.JobPurge, PurgeJob)
	boot.Register(boot.Hook{Name: "score.purge", Order: purgeBootOrder, Run: func(app core.App) error {
		return app.Cron().Add(PurgeCronID, PurgeSchedule, func() {
			if err := worker.Enqueue(app, model.JobPurge, ""); err != nil {
				logx.Warn(app, "could not queue purge", "error", err.Error())
			}
		})
	}})
}

func PurgeJob(_ context.Context, app core.App, _ *core.Record) error {
	return Purge(app, time.Now().UTC())
}

func Purge(app core.App, now time.Time) error {
	if err := purgeDeletedParticipants(app); err != nil {
		return err
	}
	return purgeExpiredSessions(app, now)
}

func purgeDeletedParticipants(app core.App) error {
	participants, err := app.FindRecordsByFilter("participants", "deleted = true", "", 0, 0)
	if err != nil {
		return err
	}
	for _, participant := range participants {
		if err := app.RunInTransaction(func(tx core.App) error { return purgeParticipant(tx, participant) }); err != nil {
			return err
		}
	}
	return nil
}

func purgeParticipant(app core.App, participant *core.Record) error {
	if err := deleteWhere(app, "devices", dbx.HashExp{"participant": participant.Id}); err != nil {
		return err
	}
	runs, err := app.FindRecordsByFilter("runs", "participant = {:p}", "", 0, 0, dbx.Params{"p": participant.Id})
	if err != nil {
		return err
	}
	for _, run := range runs {
		assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:run}", "", 0, 0, dbx.Params{"run": run.Id})
		if err != nil {
			return err
		}
		for _, at := range assignments {
			for _, collection := range assignmentDataCollections {
				if err := deleteWhere(app, collection, dbx.HashExp{"assignment_task": at.Id}); err != nil {
					return err
				}
			}
		}
		if err := deleteReport(app, run); err != nil {
			return err
		}
		if err := app.Delete(run); err != nil {
			return err
		}
	}
	return forgetIdentity(app, participant)
}

func forgetIdentity(app core.App, participant *core.Record) error {
	if participant.GetString("display_name") == "" && participant.GetString("email") == "" && participant.GetString("github_id") == "" {
		return nil
	}
	participant.Set("display_name", "")
	participant.Set("email", "")
	participant.Set("github_id", "")
	return app.Save(participant)
}

func deleteReport(app core.App, run *core.Record) error {
	if run.GetString("report") != "" {
		run.Set("report", "")
		if err := app.Save(run); err != nil {
			return err
		}
	}
	reports, err := app.FindRecordsByFilter("reports", "run = {:run}", "", 0, 0, dbx.Params{"run": run.Id})
	if err != nil {
		return err
	}
	for _, report := range reports {
		report.Set("deleted", true)
		if err := app.Save(report); err != nil {
			return err
		}
		if err := app.Delete(report); err != nil {
			return err
		}
	}
	return nil
}

func deleteWhere(app core.App, collection string, where dbx.Expression) error {
	var records []*core.Record
	if err := app.RecordQuery(collection).AndWhere(where).All(&records); err != nil {
		return err
	}
	for _, record := range records {
		if err := app.Delete(record); err != nil {
			return err
		}
	}
	return nil
}

func retentionDays(app core.App, session *core.Record) int {
	if days := session.GetInt("retention_days"); days > 0 {
		return days
	}
	if row, err := app.FindFirstRecordByFilter("settings", "id != ''"); err == nil {
		if days := row.GetInt("default_retention_days"); days > 0 {
			return days
		}
	}
	return DefaultRetentionDays
}

func ClosedAt(session *core.Record) time.Time {
	if closes := session.GetDateTime("closes_at"); !closes.IsZero() {
		return closes.Time()
	}
	return session.GetDateTime("updated").Time()
}

func RetentionPassed(app core.App, session *core.Record, now time.Time) bool {
	status := model.SessionStatus(session.GetString("status"))
	if status != model.SessionClosed && status != model.SessionArchived {
		return false
	}
	return !now.Before(ClosedAt(session).AddDate(0, 0, retentionDays(app, session)))
}

func purgeExpiredSessions(app core.App, now time.Time) error {
	sessions, err := app.FindRecordsByFilter("sessions", "status = 'closed' || status = 'archived'", "", 0, 0)
	if err != nil {
		return err
	}
	for _, session := range sessions {
		if !RetentionPassed(app, session, now) {
			continue
		}
		if err := app.RunInTransaction(func(tx core.App) error { return purgeSessionData(tx, session.Id) }); err != nil {
			return err
		}
	}
	return nil
}

func purgeSessionData(app core.App, sessionID string) error {
	var assignments []*core.Record
	err := app.RecordQuery("assignment_tasks").
		InnerJoin("runs", dbx.NewExp("runs.id = assignment_tasks.run")).
		AndWhere(dbx.HashExp{"runs.session": sessionID}).
		All(&assignments)
	if err != nil {
		return err
	}
	for _, at := range assignments {
		for _, collection := range retentionCollections {
			if err := deleteWhere(app, collection, dbx.HashExp{"assignment_task": at.Id}); err != nil {
				return err
			}
		}
		if err := clearSubmissionFiles(app, at.Id); err != nil {
			return err
		}
		if err := clearJudge(app, at.Id); err != nil {
			return err
		}
	}
	return nil
}

func clearSubmissionFiles(app core.App, atID string) error {
	submission, err := optional(app.FindFirstRecordByFilter("submissions", "assignment_task = {:at}", dbx.Params{"at": atID}))
	if err != nil || submission == nil {
		return err
	}
	if submission.GetString("diff") == "" && submission.GetString("trajectory") == "" {
		return nil
	}
	submission.Set("diff", "")
	submission.Set("trajectory", "")
	return app.Save(submission)
}

func clearJudge(app core.App, atID string) error {
	result, err := optional(app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID}))
	if err != nil || result == nil {
		return err
	}
	raw := result.GetString("judge")
	if raw == "" || raw == "null" {
		return nil
	}
	result.Set("judge", nil)
	return app.Save(result)
}
