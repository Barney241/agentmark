package admin

import (
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	ParticipantPath     = "/api/am/admin/participants/{id}"
	DeviceRevokePath    = "/api/am/admin/devices/{id}/revoke"
	DeviceApprovalTTL   = 30 * time.Minute
	minDeleteReasonSize = 3
)

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: ParticipantPath + "/reset", Handle: resetParticipant})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: ParticipantPath + "/approve-device", Handle: approveDevice})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodDelete, Path: ParticipantPath, Handle: deleteParticipant})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: DeviceRevokePath, Handle: revokeDevice})
}

var participantFields = []string{"display_name", "track", "claimed_at", "deleted", "device_approved_until"}

type ParticipantView struct {
	ID                  string       `json:"id"`
	Session             string       `json:"session"`
	DisplayName         string       `json:"display_name"`
	Track               string       `json:"track"`
	ClaimedAt           *time.Time   `json:"claimed_at"`
	Deleted             bool         `json:"deleted"`
	DeviceApprovedUntil *time.Time   `json:"device_approved_until"`
	Devices             []DeviceView `json:"devices"`
}

func viewParticipant(app core.App, record *core.Record) ParticipantView {
	return ParticipantView{
		ID: record.Id, Session: record.GetString("session"), DisplayName: record.GetString("display_name"),
		Track: record.GetString("track"), ClaimedAt: optionalTime(record, "claimed_at"), Deleted: record.GetBool("deleted"),
		DeviceApprovedUntil: optionalTime(record, "device_approved_until"), Devices: devicesOf(app, record.Id),
	}
}

func resetParticipant(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("participants", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	before := snapshot(record, participantFields...)
	reset, err := api.ResetParticipant(e.App, record.Id)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit(e, "participant.reset", "participants/"+record.Id, before, snapshot(reset, participantFields...), ""); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, viewParticipant(e.App, reset))
}

func approveDevice(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("participants", e.Request.PathValue("id"))
	if err != nil || record.GetBool("deleted") {
		return notFound(e)
	}
	before := snapshot(record, participantFields...)
	record.Set("device_approved_until", time.Now().UTC().Add(DeviceApprovalTTL))
	if err := e.App.Save(record); err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit(e, "device.approve", "participants/"+record.Id, before, snapshot(record, participantFields...), ""); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, viewParticipant(e.App, record))
}

type deleteRequest struct {
	Confirm string `json:"confirm"`
	Reason  string `json:"reason"`
}

func deleteParticipant(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("participants", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	var req deleteRequest
	if err := decodeJSON(e, &req); err != nil {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, "invalid JSON body")
	}
	if strings.TrimSpace(req.Confirm) != record.GetString("display_name") {
		return fail(e, http.StatusUnprocessableEntity, ErrInvalidPayload, "type the participant's display name to confirm")
	}
	if len(strings.TrimSpace(req.Reason)) < minDeleteReasonSize {
		return fail(e, http.StatusUnprocessableEntity, ErrInvalidPayload, "reason required")
	}
	jobID, err := api.Tombstone(e.App, record.Id)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit(e, "participant.delete", "participants/"+record.Id, nil, map[string]any{"purge_job": jobID}, req.Reason); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusAccepted, map[string]string{"purge_job": jobID})
}

func revokeDevice(e *core.RequestEvent) error {
	device, err := e.App.FindRecordById("devices", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	before := snapshot(device, "revoked")
	device.Set("revoked", true)
	err = e.App.RunInTransaction(func(tx core.App) error {
		if err := tx.Save(device); err != nil {
			return err
		}
		return api.InvalidateLinkCodes(tx, device.GetString("participant"))
	})
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit(e, "device.revoke", "devices/"+device.Id, before, snapshot(device, "revoked"), ""); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, DeviceView{
		ID: device.Id, Name: device.GetString("name"), LastSeen: optionalTime(device, "last_seen"), Revoked: true,
	})
}
