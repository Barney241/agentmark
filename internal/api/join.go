package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	JoinFailureLimit  = 30
	joinFailureWindow = time.Minute
	authFailureTTL    = time.Hour
	LinkCodeTTL       = 10 * time.Minute
	LinkFailureLimit  = 30
	linkFailureWindow = LinkCodeTTL
)

func init() {
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodPost, Path: "/api/am/join", Handle: join})
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodPost, Path: "/api/am/link", Handle: createLink})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodPost, Path: "/api/am/link/claim", Handle: claimLink})
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodGet, Path: "/api/am/session", Handle: getSession})
}

type joinRequest struct {
	Code       string `json:"code"`
	Email      string `json:"email"`
	DeviceName string `json:"device_name"`
}

type SessionView struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Code        string        `json:"code"`
	Status      string        `json:"status"`
	NTasks      int           `json:"n_tasks"`
	TimeBoxMin  int           `json:"time_box_min"`
	TrackChoice bool          `json:"track_choice"`
	Tracks      []model.Track `json:"tracks"`
}

type ParticipantView struct {
	DisplayName string `json:"display_name"`
	Track       string `json:"track,omitempty"`
}

func sessionView(session *core.Record) SessionView {
	view := SessionView{
		ID:          session.Id,
		Title:       session.GetString("title"),
		Code:        session.GetString("code"),
		Status:      session.GetString("status"),
		NTasks:      session.GetInt("n_tasks"),
		TimeBoxMin:  session.GetInt("time_box_min"),
		TrackChoice: session.GetBool("track_choice"),
		Tracks:      []model.Track{},
	}
	_ = session.UnmarshalJSONField("tracks", &view.Tracks)
	return view
}

func join(e *core.RequestEvent) error {
	var req joinRequest
	if err := decodeJSON(e, &req); err != nil {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, "invalid JSON body")
	}
	code := normalizeCode(req.Code)
	failureKey := ipKey(e, code)
	failures, err := recentFailures(e.App, model.AuthFailureJoin, failureKey, joinFailureWindow)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if failures >= JoinFailureLimit {
		return fail(e, http.StatusTooManyRequests, ErrRateLimited, "too many failed joins; wait a minute")
	}
	unknown := func() error {
		if err := recordFailure(e.App, model.AuthFailureJoin, failureKey); err != nil {
			return e.InternalServerError("", err)
		}
		return fail(e, http.StatusNotFound, ErrUnknownCode, unknownCodeMessage)
	}
	session, err := e.App.FindFirstRecordByFilter("sessions", "code = {:code}", dbx.Params{"code": code})
	if err != nil {
		return unknown()
	}
	participant, err := e.App.FindFirstRecordByFilter("participants", "session = {:s} && email = {:email}",
		dbx.Params{"s": session.Id, "email": NormalizeEmail(req.Email)})
	if err != nil {
		return unknown()
	}
	if participant.GetBool("deleted") {
		return fail(e, http.StatusConflict, ErrDeleted, "this roster row was deleted and cannot join again")
	}
	switch model.SessionStatus(session.GetString("status")) {
	case model.SessionClosed, model.SessionArchived:
		return fail(e, http.StatusConflict, ErrSessionClosed, "this session is closed")
	case model.SessionDraft, model.SessionStopped:
		return fail(e, http.StatusConflict, ErrNotOpen, "this session is not open yet")
	}
	var token string
	linkRequired := false
	err = e.App.RunInTransaction(func(tx core.App) error {
		fresh, err := tx.FindRecordById("participants", participant.Id)
		if err != nil {
			return err
		}
		approved := fresh.GetDateTime("device_approved_until").Time()
		switch {
		case fresh.GetDateTime("claimed_at").IsZero():
			fresh.Set("claimed_at", now())
		case approved.After(now()):
			fresh.Set("device_approved_until", nil)
		default:
			linkRequired = true
			return nil
		}
		if err := tx.Save(fresh); err != nil {
			return err
		}
		participant = fresh
		token, err = IssueDevice(tx, fresh.Id, req.DeviceName)
		return err
	})
	if err != nil {
		return e.InternalServerError("", err)
	}
	if linkRequired {
		return e.JSON(http.StatusAccepted, map[string]string{
			"error":   ErrLinkRequired,
			"message": "this roster row is claimed on another device: run `agentmark link` there, or ask the organizer to approve this device",
		})
	}
	displayName := participant.GetString("display_name")
	if err := Feed(e.App, session.Id, model.FeedJoined, displayName, "", displayName+" joined"); err != nil {
		e.App.Logger().Warn("feed event failed", "error", err)
	}
	return e.JSON(http.StatusOK, map[string]any{
		"device_token": token,
		"participant":  ParticipantView{DisplayName: displayName, Track: participant.GetString("track")},
		"session":      sessionView(session),
	})
}

func recentFailures(app core.App, kind model.AuthFailureKind, key string, window time.Duration) (int, error) {
	total, err := app.CountRecords("auth_failures", dbx.NewExp("kind = {:k} AND key_hash = {:h} AND at >= {:since}",
		dbx.Params{"k": string(kind), "h": key, "since": now().Add(-window).Format(timeLayout)}))
	return int(total), err
}

const timeLayout = "2006-01-02 15:04:05.000Z"

func RecentFailures(app core.App, kind model.AuthFailureKind, key string, window time.Duration) (int, error) {
	return recentFailures(app, kind, key, window)
}

func RecordFailure(app core.App, kind model.AuthFailureKind, key string) error {
	return recordFailure(app, kind, key)
}

func recordFailure(app core.App, kind model.AuthFailureKind, key string) error {
	collection, err := app.FindCollectionByNameOrId("auth_failures")
	if err != nil {
		return err
	}
	if _, err := app.DB().NewQuery("DELETE FROM auth_failures WHERE at < {:cutoff}").
		Bind(dbx.Params{"cutoff": now().Add(-authFailureTTL).Format(timeLayout)}).Execute(); err != nil {
		return err
	}
	row := core.NewRecord(collection)
	row.Set("kind", string(kind))
	row.Set("key_hash", key)
	row.Set("at", now())
	return app.Save(row)
}

func createLink(e *core.RequestEvent) error {
	participant := authedParticipant(e)
	collection, err := e.App.FindCollectionByNameOrId("link_codes")
	if err != nil {
		return e.InternalServerError("", err)
	}
	code := NewJoinCode()
	expires := now().Add(LinkCodeTTL)
	row := core.NewRecord(collection)
	row.Set("participant", participant.Id)
	row.Set("code_hash", Hash(normalizeLinkCode(code)))
	row.Set("expires", expires)
	if err := e.App.Save(row); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"link_code": code, "expires": expires})
}

func normalizeLinkCode(code string) string {
	return strings.ReplaceAll(normalizeCode(code), "-", "")
}

type claimRequest struct {
	Code       string `json:"code"`
	DeviceName string `json:"device_name"`
}

func claimLink(e *core.RequestEvent) error {
	var req claimRequest
	if err := decodeJSON(e, &req); err != nil {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, "invalid JSON body")
	}
	failureKey := ipKey(e, "link")
	failures, err := recentFailures(e.App, model.AuthFailureLink, failureKey, linkFailureWindow)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if failures >= LinkFailureLimit {
		return fail(e, http.StatusTooManyRequests, ErrRateLimited, "too many failed link claims; wait a few minutes")
	}
	var token string
	expired := false
	err = e.App.RunInTransaction(func(tx core.App) error {
		row, err := tx.FindFirstRecordByFilter("link_codes", "code_hash = {:h}", dbx.Params{"h": Hash(normalizeLinkCode(req.Code))})
		if errors.Is(err, sql.ErrNoRows) {
			expired = true
			return nil
		}
		if err != nil {
			return err
		}
		if row.GetBool("used") || !row.GetDateTime("expires").Time().After(now()) {
			expired = true
			return nil
		}
		participant, err := tx.FindRecordById("participants", row.GetString("participant"))
		if err != nil || participant.GetBool("deleted") {
			expired = true
			return nil
		}
		row.Set("used", true)
		if err := tx.Save(row); err != nil {
			return err
		}
		token, err = IssueDevice(tx, participant.Id, req.DeviceName)
		return err
	})
	if err != nil {
		return e.InternalServerError("", err)
	}
	if expired {
		if err := recordFailure(e.App, model.AuthFailureLink, failureKey); err != nil {
			return e.InternalServerError("", err)
		}
		return fail(e, http.StatusGone, ErrExpired, "link code expired or already used")
	}
	return e.JSON(http.StatusOK, map[string]string{"device_token": token})
}

func getSession(e *core.RequestEvent) error {
	participant := authedParticipant(e)
	session, err := e.App.FindRecordById("sessions", participant.GetString("session"))
	if err != nil {
		return e.InternalServerError("", err)
	}
	body := map[string]any{
		"session":     sessionView(session),
		"participant": ParticipantView{DisplayName: participant.GetString("display_name"), Track: participant.GetString("track")},
		"server_now":  now(),
	}
	if run, err := activeRun(e.App, session.Id, participant.Id); err == nil {
		body["run"] = map[string]any{
			"id": run.Id, "status": run.GetString("status"),
			"started_at": run.GetDateTime("started_at").Time(), "deadline": run.GetDateTime("deadline").Time(),
		}
	}
	return e.JSON(http.StatusOK, body)
}

func activeRun(app core.App, sessionID, participantID string) (*core.Record, error) {
	return app.FindFirstRecordByFilter("runs", "session = {:s} && participant = {:p} && status != 'reset'",
		dbx.Params{"s": sessionID, "p": participantID})
}

func ActiveRun(app core.App, sessionID, participantID string) (*core.Record, error) {
	return activeRun(app, sessionID, participantID)
}
