package api_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/model"
)

const nameJoinCode = "NAME-JN01"

type joinReply struct {
	status      int
	Error       string `json:"error"`
	Message     string `json:"message"`
	DeviceToken string `json:"device_token"`
	Participant struct {
		DisplayName string `json:"display_name"`
	} `json:"participant"`
}

func openNameSession(t *testing.T) (*apptest.App, string) {
	t.Helper()
	app := apptest.New(t, apptest.Config(t, nil))
	session := apptest.Save(t, app, "sessions", map[string]any{"code": nameJoinCode, "title": "Names", "status": "open", "n_tasks": 1, "time_box_min": 30})
	return app, session.Id
}

func joinWith(t *testing.T, app *apptest.App, body map[string]string) joinReply {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := app.Do(http.MethodPost, "/api/am/join", string(raw), map[string]string{"Content-Type": "application/json", "X-Forwarded-For": requestIP})
	reply := joinReply{status: rec.Code}
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
		t.Fatalf("join reply %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return reply
}

func joinByName(t *testing.T, app *apptest.App, name string) joinReply {
	t.Helper()
	return joinWith(t, app, map[string]string{"code": nameJoinCode, "name": name, "device_name": "laptop"})
}

func TestJoinByNameCreatesAndClaimsAParticipant(t *testing.T) {
	app, sessionID := openNameSession(t)
	reply := joinByName(t, app, "  Pavel   Adamek ")
	if reply.status != http.StatusOK || !strings.HasPrefix(reply.DeviceToken, api.DeviceTokenPrefix) || reply.Participant.DisplayName != "Pavel Adamek" {
		t.Fatalf("join by name = %+v", reply)
	}
	participant, err := app.FindFirstRecordByFilter("participants", "session = {:s} && name_key = 'pavel adamek'", map[string]any{"s": sessionID})
	if err != nil {
		t.Fatal(err)
	}
	if participant.GetString("email") != "" || participant.GetDateTime("claimed_at").IsZero() {
		t.Fatalf("participant email=%q claimed_at=%v", participant.GetString("email"), participant.GetDateTime("claimed_at"))
	}
	if count, _ := app.CountRecords("feed_events", dbx.HashExp{"message": "Pavel Adamek joined"}); count != 1 {
		t.Fatalf("feed events for the join = %d", count)
	}
}

func TestJoinByNameIgnoresCaseAndSpacing(t *testing.T) {
	app, _ := openNameSession(t)
	if reply := joinByName(t, app, "Ada Lovelace"); reply.status != http.StatusOK {
		t.Fatalf("first join = %+v", reply)
	}
	reply := joinByName(t, app, " ada   LOVELACE")
	if reply.status != http.StatusConflict || reply.Error != api.ErrNameTaken || reply.DeviceToken != "" {
		t.Fatalf("second join with the same name = %+v", reply)
	}
	for _, hint := range []string{"surname initial", "agentmark link"} {
		if !strings.Contains(reply.Message, hint) {
			t.Fatalf("name_taken message %q lacks %q", reply.Message, hint)
		}
	}
}

func TestJoinByNameClaimsAPreloadedName(t *testing.T) {
	app, sessionID := openNameSession(t)
	preloaded := apptest.Save(t, app, "participants", map[string]any{"session": sessionID, "display_name": "Grace Hopper", "name_key": "grace hopper"})
	reply := joinByName(t, app, "grace hopper")
	if reply.status != http.StatusOK || reply.Participant.DisplayName != "Grace Hopper" {
		t.Fatalf("join of a preloaded name = %+v", reply)
	}
	if count, _ := app.CountRecords("participants", dbx.HashExp{"session": sessionID}); count != 1 {
		t.Fatalf("participants after claiming %s = %d", preloaded.Id, count)
	}
}

func TestJoinByNameAfterAdminApprovalIssuesASecondDevice(t *testing.T) {
	app, _ := openNameSession(t)
	joinByName(t, app, "Linus")
	participant, err := app.FindFirstRecordByFilter("participants", "name_key = 'linus'")
	if err != nil {
		t.Fatal(err)
	}
	participant.Set("device_approved_until", api.Clock().Add(api.LinkCodeTTL))
	if err := app.Save(participant); err != nil {
		t.Fatal(err)
	}
	if reply := joinByName(t, app, "Linus"); reply.status != http.StatusOK {
		t.Fatalf("approved second device = %+v", reply)
	}
	if reply := joinByName(t, app, "Linus"); reply.Error != api.ErrNameTaken {
		t.Fatalf("approval is used up after one device, got %+v", reply)
	}
}

func TestJoinByADeletedNameIsRefused(t *testing.T) {
	app, sessionID := openNameSession(t)
	apptest.Save(t, app, "participants", map[string]any{"session": sessionID, "display_name": "Eve", "name_key": "eve", "deleted": true})
	if reply := joinByName(t, app, "EVE"); reply.status != http.StatusConflict || reply.Error != api.ErrDeleted {
		t.Fatalf("join of a deleted name = %+v", reply)
	}
}

func TestJoinNeedsExactlyOneOfNameAndEmail(t *testing.T) {
	app, _ := openNameSession(t)
	cases := map[string]map[string]string{
		"both":    {"code": nameJoinCode, "name": "Ada", "email": "ada@example.com"},
		"neither": {"code": nameJoinCode, "name": "  "},
	}
	for label, body := range cases {
		if reply := joinWith(t, app, body); reply.status != http.StatusBadRequest || reply.Error != api.ErrBadRequest {
			t.Fatalf("%s: %+v", label, reply)
		}
	}
}

func TestJoinByNameRejectsBadNames(t *testing.T) {
	app, _ := openNameSession(t)
	for _, name := range []string{strings.Repeat("x", api.MaxNameRunes+1), "Ada\x07", "Ada\nBob", "ada@example.com"} {
		if reply := joinByName(t, app, name); reply.status != http.StatusBadRequest || reply.Error != api.ErrBadRequest {
			t.Fatalf("name %q: %+v", name, reply)
		}
	}
	if reply := joinByName(t, app, strings.Repeat("ž", api.MaxNameRunes)); reply.status != http.StatusOK {
		t.Fatalf("a 40-rune name is allowed: %+v", reply)
	}
}

func TestJoinByNameKeepsSessionAndCodeChecks(t *testing.T) {
	app, sessionID := openNameSession(t)
	if reply := joinWith(t, app, map[string]string{"code": "NAME-0000", "name": "Ada"}); reply.status != http.StatusNotFound || reply.Error != api.ErrUnknownCode {
		t.Fatalf("unknown code = %+v", reply)
	}
	session, err := app.FindRecordById("sessions", sessionID)
	if err != nil {
		t.Fatal(err)
	}
	session.Set("status", string(model.SessionClosed))
	if err := app.Save(session); err != nil {
		t.Fatal(err)
	}
	if reply := joinByName(t, app, "Ada"); reply.status != http.StatusConflict || reply.Error != api.ErrSessionClosed {
		t.Fatalf("closed session = %+v", reply)
	}
}

func TestNameJoinFailuresCountTowardTheJoinLimit(t *testing.T) {
	app, _ := openNameSession(t)
	joinByName(t, app, "Ada")
	for range api.JoinFailureLimit {
		joinByName(t, app, "Ada")
	}
	if reply := joinByName(t, app, "Someone New"); reply.status != http.StatusTooManyRequests {
		t.Fatalf("after %d name_taken answers the next join = %+v", api.JoinFailureLimit, reply)
	}
}

func TestCleanName(t *testing.T) {
	cases := map[string]struct {
		want string
		err  error
	}{
		" Mary   O'Brien ": {want: "Mary O'Brien"},
		"":                 {err: api.ErrNameEmpty},
		"Tab\there":        {err: api.ErrNameControlChars},
		"bob@example.com":  {err: api.ErrNameIsEmail},
		"Bob @ home":       {want: "Bob @ home"},
	}
	for raw, want := range cases {
		got, err := api.CleanName(raw)
		if got != want.want || !errors.Is(err, want.err) {
			t.Errorf("CleanName(%q) = %q, %v; want %q, %v", raw, got, err, want.want, want.err)
		}
	}
	if api.NameKey(" Mary  O'BRIEN") != "mary o'brien" {
		t.Errorf("NameKey = %q", api.NameKey(" Mary  O'BRIEN"))
	}
}
