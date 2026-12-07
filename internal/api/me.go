package api

import (
	"net/http"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const DeleteConfirmation = "DELETE"

func init() {
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodDelete, Path: "/api/am/me", Handle: deleteMe})
}

type deleteRequest struct {
	Confirm string `json:"confirm"`
}

func deleteMe(e *core.RequestEvent) error {
	var req deleteRequest
	if err := decodeJSON(e, &req); err != nil || req.Confirm != DeleteConfirmation {
		return fail(e, http.StatusUnprocessableEntity, ErrInvalidPayload, `confirm must be "DELETE"`)
	}
	jobID, err := Tombstone(e.App, authedParticipant(e).Id)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusAccepted, map[string]string{"purge_job": jobID})
}

func Tombstone(app core.App, participantID string) (string, error) {
	var jobID string
	err := app.RunInTransaction(func(tx core.App) error {
		participant, err := tx.FindRecordById("participants", participantID)
		if err != nil {
			return err
		}
		participant.Set("deleted", true)
		participant.Set("device_approved_until", nil)
		if err := tx.Save(participant); err != nil {
			return err
		}
		if err := RevokeDevices(tx, participantID); err != nil {
			return err
		}
		if err := markReportsDeleted(tx, participantID); err != nil {
			return err
		}
		if err := removeBoardRows(tx, participant); err != nil {
			return err
		}
		collection, err := tx.FindCollectionByNameOrId("jobs")
		if err != nil {
			return err
		}
		job := core.NewRecord(collection)
		job.Set("kind", string(model.JobPurge))
		job.Set("status", string(model.JobQueued))
		job.Set("run_after", now())
		job.Set("payload", map[string]any{"participant_id": participantID})
		if err := tx.Save(job); err != nil {
			return err
		}
		jobID = job.Id
		return nil
	})
	return jobID, err
}

func markReportsDeleted(app core.App, participantID string) error {
	runs, err := app.FindRecordsByFilter("runs", "participant = {:p}", "", 0, 0, dbx.Params{"p": participantID})
	if err != nil {
		return err
	}
	for _, run := range runs {
		reportID := run.GetString("report")
		if reportID == "" {
			continue
		}
		report, err := app.FindRecordById("reports", reportID)
		if err != nil {
			continue
		}
		report.Set("deleted", true)
		if err := app.Save(report); err != nil {
			return err
		}
	}
	return nil
}

func removeBoardRow(app core.App, run, participant *core.Record) error {
	_, err := app.DB().NewQuery("DELETE FROM board_rows WHERE session = {:s} AND display_name = {:n}").
		Bind(dbx.Params{"s": run.GetString("session"), "n": participant.GetString("display_name")}).Execute()
	return err
}

func removeBoardRows(app core.App, participant *core.Record) error {
	runs, err := app.FindRecordsByFilter("runs", "participant = {:p}", "", 0, 0, dbx.Params{"p": participant.Id})
	if err != nil {
		return err
	}
	for _, run := range runs {
		if err := removeBoardRow(app, run, participant); err != nil {
			return err
		}
	}
	return nil
}

func ResetParticipant(app core.App, participantID string) (*core.Record, error) {
	var participant *core.Record
	err := app.RunInTransaction(func(tx core.App) error {
		var err error
		participant, err = tx.FindRecordById("participants", participantID)
		if err != nil {
			return err
		}
		if err := RevokeDevices(tx, participantID); err != nil {
			return err
		}
		runs, err := tx.FindRecordsByFilter("runs", "participant = {:p} && status != 'reset'", "", 0, 0, dbx.Params{"p": participantID})
		if err != nil {
			return err
		}
		for _, run := range runs {
			run.Set("status", string(model.RunReset))
			if err := tx.Save(run); err != nil {
				return err
			}
			if err := removeBoardRow(tx, run, participant); err != nil {
				return err
			}
		}
		participant.Set("claimed_at", nil)
		participant.Set("track", "")
		participant.Set("device_approved_until", nil)
		return tx.Save(participant)
	})
	return participant, err
}
