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
	"github.com/Barney241/agentmark/internal/registry"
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
	Name       string `json:"name"`
	DeviceName string `json:"device_name"`
	Pair       string `json:"pair"`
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

type joinAttempt struct {
	event      *core.RequestEvent
	failureKey string
	deviceName string
	pair       string
}

func join(e *core.RequestEvent) error {
	var req joinRequest
	if err := decodeJSON(e, &req); err != nil {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, "invalid JSON body")
	}
	byName, byEmail := strings.TrimSpace(req.Name) != "", strings.TrimSpace(req.Email) != ""
	if byName == byEmail {
		return fail(e, http.StatusBadRequest, ErrBadRequest, "send either your name or your roster email, not both")
	}
	name, err := cleanNameIfGiven(req.Name, byName)
	if err != nil {
		return fail(e, http.StatusBadRequest, ErrBadRequest, err.Error())
	}
	code := normalizeCode(req.Code)
	attempt := joinAttempt{event: e, failureKey: ipKey(e, code), deviceName: req.DeviceName, pair: strings.TrimSpace(req.Pair)}
	failures, err := recentFailures(e.App, model.AuthFailureJoin, attempt.failureKey, joinFailureWindow)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if failures >= JoinFailureLimit {
		return fail(e, http.StatusTooManyRequests, ErrRateLimited, "too many failed joins; wait a minute")
	}
	session, err := e.App.FindFirstRecordByFilter("sessions", "code = {:code}", dbx.Params{"code": code})
	if err != nil && byName {
		return attempt.failed(http.StatusNotFound, ErrUnknownCode, unknownSessionMessage)
	}
	if err != nil {
		return attempt.failed(http.StatusNotFound, ErrUnknownCode, unknownCodeMessage)
	}
	if byName {
		return attempt.byName(session, name)
	}
	return attempt.byEmail(session, NormalizeEmail(req.Email))
}

func cleanNameIfGiven(raw string, given bool) (string, error) {
	if !given {
		return "", nil
	}
	return CleanName(raw)
}

func (a joinAttempt) failed(status int, code, message string) error {
	if err := recordFailure(a.event.App, model.AuthFailureJoin, a.failureKey); err != nil {
		return a.event.InternalServerError("", err)
	}
	return fail(a.event, status, code, message)
}

func (a joinAttempt) byEmail(session *core.Record, email string) error {
	e := a.event
	participant, err := e.App.FindFirstRecordByFilter("participants", "session = {:s} && email = {:email}",
		dbx.Params{"s": session.Id, "email": email})
	if err != nil {
		return a.failed(http.StatusNotFound, ErrUnknownCode, unknownCodeMessage)
	}
	if participant.GetBool("deleted") {
		return fail(e, http.StatusConflict, ErrDeleted, "this roster row was deleted and cannot join again")
	}
	if refused := joinRefusal(session); refused != nil {
		return fail(e, http.StatusConflict, refused.code, refused.message)
	}
	var claim deviceClaim
	err = e.App.RunInTransaction(func(tx core.App) error {
		fresh, err := tx.FindRecordById("participants", participant.Id)
		if err != nil {
			return err
		}
		claim, err = claimDevice(tx, fresh, a.deviceName)
		return err
	})
	if err != nil {
		return e.InternalServerError("", err)
	}
	if !claim.granted() {
		return e.JSON(http.StatusAccepted, map[string]string{
			"error":   ErrLinkRequired,
			"message": "this roster row is claimed on another device: run `agentmark link` there, or ask the organizer to approve this device",
		})
	}
	return a.joined(session, claim)
}

func (a joinAttempt) byName(session *core.Record, name string) error {
	e := a.event
	if refused := joinRefusal(session); refused != nil {
		return fail(e, http.StatusConflict, refused.code, refused.message)
	}
	var claim deviceClaim
	blocked := ""
	err := e.App.RunInTransaction(func(tx core.App) error {
		participant, err := ParticipantByName(tx, session.Id, name)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			participant, err = newNamedParticipant(tx, session.Id, name)
		case err != nil:
			return err
		case participant.GetBool("deleted"):
			blocked = nameUnavailableMessage(name)
			return nil
		case participant.GetString("email") != "":
			blocked = rosterNameMessage(name, session.GetString("code"))
			return nil
		}
		if err != nil {
			return err
		}
		claim, err = claimDevice(tx, participant, a.deviceName)
		if err == nil && !claim.granted() {
			blocked = nameTakenMessage(name)
		}
		return err
	})
	switch {
	case err != nil:
		return e.InternalServerError("", err)
	case blocked != "":
		return fail(e, http.StatusConflict, ErrNameTaken, blocked)
	}
	return a.joined(session, claim)
}

const pickAnotherName = "Pick another name, for example add your surname initial."

func nameTakenMessage(name string) string {
	return "someone in this session already joined as \"" + name + "\". " + pickAnotherName + " " +
		"If that is you, run `agentmark link` on the machine you joined from, or ask the organizer to approve this device."
}

func rosterNameMessage(name, code string) string {
	return "\"" + name + "\" is on this session's roster with an email. " +
		"If that is you, join with your roster email: agentmark join --email <your roster email> " + code + ". Otherwise: " + pickAnotherName
}

func nameUnavailableMessage(name string) string {
	return "the name \"" + name + "\" is not available in this session. " + pickAnotherName
}

type refusal struct {
	code    string
	message string
}

func joinRefusal(session *core.Record) *refusal {
	switch model.SessionStatus(session.GetString("status")) {
	case model.SessionClosed, model.SessionArchived:
		return &refusal{code: ErrSessionClosed, message: "this session is closed"}
	case model.SessionDraft, model.SessionStopped:
		return &refusal{code: ErrNotOpen, message: "this session is not open yet"}
	}
	return nil
}

func ParticipantByName(app core.App, sessionID, name string) (*core.Record, error) {
	matches, err := app.FindRecordsByFilter("participants", "session = {:s} && name_key = {:k}", "deleted", 1, 0,
		dbx.Params{"s": sessionID, "k": NameKey(name)})
	if err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, sql.ErrNoRows
	}
	return matches[0], nil
}

func NameInUse(app core.App, sessionID, name, exceptID string) bool {
	holder, err := ParticipantByName(app, sessionID, name)
	return err == nil && !holder.GetBool("deleted") && holder.Id != exceptID
}

func newNamedParticipant(app core.App, sessionID, name string) (*core.Record, error) {
	collection, err := app.FindCollectionByNameOrId("participants")
	if err != nil {
		return nil, err
	}
	participant := core.NewRecord(collection)
	participant.Set("session", sessionID)
	participant.Set("display_name", name)
	participant.Set("name_key", NameKey(name))
	return participant, nil
}

type deviceClaim struct {
	participant *core.Record
	token       string
}

func (c deviceClaim) granted() bool { return c.token != "" }

func claimDevice(app core.App, participant *core.Record, deviceName string) (deviceClaim, error) {
	switch {
	case participant.GetDateTime("claimed_at").IsZero():
		participant.Set("claimed_at", now())
	case participant.GetDateTime("device_approved_until").Time().After(now()):
		participant.Set("device_approved_until", nil)
	default:
		return deviceClaim{}, nil
	}
	if err := app.Save(participant); err != nil {
		return deviceClaim{}, err
	}
	token, err := IssueDevice(app, participant.Id, deviceName)
	return deviceClaim{participant: participant, token: token}, err
}

func (a joinAttempt) joined(session *core.Record, claim deviceClaim) error {
	e := a.event
	displayName := claim.participant.GetString("display_name")
	browser := pairBrowser(e.App, a.pair, claim)
	if err := Feed(e.App, session.Id, model.FeedJoined, displayName, "", displayName+" joined"); err != nil {
		e.App.Logger().Warn("feed event failed", "error", err)
	}
	requirements, err := SessionRequirements(e.App, session)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]any{
		"device_token":   claim.token,
		"participant":    ParticipantView{DisplayName: displayName, Track: claim.participant.GetString("track")},
		"session":        sessionView(session),
		"requirements":   requirements,
		"paired":         browser != nil,
		"paired_browser": browser,
	})
}

type PairedBrowser struct {
	OpenedAt time.Time `json:"opened_at"`
	Browser  string    `json:"browser"`
}

type PairingBinder func(app core.App, pairCode, participantID, deviceID string) (*PairedBrowser, error)

var BrowserPairing = registry.NewSlot[PairingBinder](func(core.App, string, string, string) (*PairedBrowser, error) { return nil, nil })

func pairBrowser(app core.App, pairCode string, claim deviceClaim) *PairedBrowser {
	if pairCode == "" {
		return nil
	}
	device, err := app.FindFirstRecordByFilter("devices", "token_hash = {:h}", dbx.Params{"h": Hash(claim.token)})
	if err != nil {
		return nil
	}
	browser, err := BrowserPairing.Get()(app, pairCode, claim.participant.Id, device.Id)
	if err != nil {
		app.Logger().Warn("browser pairing failed", "error", err)
	}
	return browser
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
	requirements, err := SessionRequirements(e.App, session)
	if err != nil {
		return e.InternalServerError("", err)
	}
	body := map[string]any{
		"session":      sessionView(session),
		"participant":  ParticipantView{DisplayName: participant.GetString("display_name"), Track: participant.GetString("track")},
		"server_now":   now(),
		"requirements": requirements,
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
