package websession

import (
	"errors"
	"net/http"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/score"
)

var (
	ErrSignedOut      = errors.New("not signed in")
	ErrIdentityEnded  = errors.New("device revoked, participant deleted or session data retired")
	sessionCollection = "web_sessions"
)

type Identity struct {
	Participant *core.Record
	Device      *core.Record
	Workshop    *core.Record
}

type Holder struct {
	Identity
	Row *core.Record
}

func identityOf(app core.App, participantID, deviceID string) (Identity, error) {
	device, err := app.FindRecordById("devices", deviceID)
	if err != nil || device.GetBool("revoked") || device.GetString("participant") != participantID {
		return Identity{}, ErrIdentityEnded
	}
	participant, err := app.FindRecordById("participants", participantID)
	if err != nil || participant.GetBool("deleted") {
		return Identity{}, ErrIdentityEnded
	}
	workshop, err := app.FindRecordById("sessions", participant.GetString("session"))
	if err != nil || score.RetentionPassed(app, workshop, now()) {
		return Identity{}, ErrIdentityEnded
	}
	return Identity{Participant: participant, Device: device, Workshop: workshop}, nil
}

func Current(app core.App, r *http.Request) (Holder, error) {
	token := cookieValue(r, CookieName)
	if token == "" {
		return Holder{}, ErrSignedOut
	}
	row, err := app.FindFirstRecordByFilter(sessionCollection, "token_hash = {:h}", dbx.Params{"h": api.Hash(token)})
	if err != nil {
		return Holder{}, ErrSignedOut
	}
	if row.GetBool("revoked") || !row.GetDateTime("expires").Time().After(now()) {
		return Holder{}, ErrSignedOut
	}
	identity, err := identityOf(app, row.GetString("participant"), row.GetString("device"))
	if err != nil {
		return Holder{}, err
	}
	return Holder{Identity: identity, Row: row}, nil
}

func startSession(e *core.RequestEvent, app core.App, identity Identity) error {
	collection, err := app.FindCollectionByNameOrId(sessionCollection)
	if err != nil {
		return err
	}
	token := newSessionToken()
	row := core.NewRecord(collection)
	row.Set("participant", identity.Participant.Id)
	row.Set("device", identity.Device.Id)
	row.Set("token_hash", api.Hash(token))
	row.Set("ip_hash", api.Hash("ip|"+e.RealIP()))
	row.Set("ua", truncate(e.Request.UserAgent(), 300))
	row.Set("expires", now().Add(SessionTTL))
	if err := app.Save(row); err != nil {
		return err
	}
	revokePrevious(app, e.Request)
	setCookie(e, CookieName, token, "/", SessionTTL, http.SameSiteLaxMode)
	return nil
}

func revokePrevious(app core.App, r *http.Request) {
	token := cookieValue(r, CookieName)
	if token == "" {
		return
	}
	_, _ = app.DB().NewQuery("UPDATE web_sessions SET revoked = TRUE WHERE token_hash = {:h}").
		Bind(dbx.Params{"h": api.Hash(token)}).Execute()
}

func truncate(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

func expiresIn(lifetime time.Duration) time.Time { return now().Add(lifetime) }
