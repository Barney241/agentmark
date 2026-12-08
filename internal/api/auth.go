package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	deviceKey        = "agentmark.device"
	participantKey   = "agentmark.participant"
	lastSeenInterval = time.Minute
)

func init() {
	boot.Register(boot.Hook{Name: "api.device_auth", Order: 20, Run: func(app core.App) error {
		if _, err := serverKey(app); err != nil {
			return err
		}
		routes.DefaultGuard(routes.Participant, deviceGuard)
		return nil
	}})
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

func deviceGuard(e *core.RequestEvent) error {
	token := bearerToken(e.Request)
	if !strings.HasPrefix(token, DeviceTokenPrefix) {
		return fail(e, http.StatusUnauthorized, ErrUnauthorized, "missing or malformed device token")
	}
	device, err := e.App.FindFirstRecordByFilter("devices", "token_hash = {:h}", dbx.Params{"h": Hash(token)})
	if errors.Is(err, sql.ErrNoRows) {
		return fail(e, http.StatusUnauthorized, ErrUnauthorized, "unknown device token")
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	if device.GetBool("revoked") {
		return fail(e, http.StatusUnauthorized, ErrDeviceRevoked, "device revoked; ask the organizer")
	}
	participant, err := e.App.FindRecordById("participants", device.GetString("participant"))
	if err != nil {
		return fail(e, http.StatusUnauthorized, ErrUnauthorized, "unknown participant")
	}
	if participant.GetBool("deleted") {
		return fail(e, http.StatusUnauthorized, ErrDeviceRevoked, "device revoked; ask the organizer")
	}
	touchDevice(e.App, device)
	e.Set(deviceKey, device)
	e.Set(participantKey, participant)
	return nil
}

func touchDevice(app core.App, device *core.Record) {
	current := now()
	if last := device.GetDateTime("last_seen").Time(); !last.IsZero() && current.Sub(last) < lastSeenInterval {
		return
	}
	device.Set("last_seen", current)
	_ = app.SaveNoValidate(device)
}

func authedParticipant(e *core.RequestEvent) *core.Record {
	participant, _ := e.Get(participantKey).(*core.Record)
	return participant
}

func authedDevice(e *core.RequestEvent) *core.Record {
	device, _ := e.Get(deviceKey).(*core.Record)
	return device
}

func AuthedParticipant(e *core.RequestEvent) *core.Record { return authedParticipant(e) }

func AuthedDevice(e *core.RequestEvent) *core.Record { return authedDevice(e) }

func IssueDevice(app core.App, participantID, name string) (string, error) {
	collection, err := app.FindCollectionByNameOrId("devices")
	if err != nil {
		return "", err
	}
	token := NewDeviceToken()
	device := core.NewRecord(collection)
	device.Set("participant", participantID)
	device.Set("token_hash", Hash(token))
	device.Set("name", truncate(strings.TrimSpace(name), 100))
	device.Set("last_seen", now())
	if err := app.Save(device); err != nil {
		return "", err
	}
	return token, nil
}

func RevokeDevices(app core.App, participantID string) error {
	devices, err := app.FindRecordsByFilter("devices", "participant = {:p} && revoked = false", "", 0, 0, dbx.Params{"p": participantID})
	if err != nil {
		return err
	}
	for _, device := range devices {
		device.Set("revoked", true)
		if err := app.Save(device); err != nil {
			return err
		}
	}
	return InvalidateLinkCodes(app, participantID)
}

func InvalidateLinkCodes(app core.App, participantID string) error {
	_, err := app.DB().NewQuery("UPDATE link_codes SET used = TRUE WHERE participant = {:p} AND used = FALSE").
		Bind(dbx.Params{"p": participantID}).Execute()
	return err
}

func truncate(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}
