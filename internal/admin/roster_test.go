package admin_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/admin"
	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
)

const testOrigin = "http://localhost:8090"

type adminClient struct {
	app    *apptest.App
	cookie string
}

func loggedIn(t *testing.T) adminClient {
	t.Helper()
	app := apptest.New(t, apptest.Config(t, nil))
	rec := app.Do(http.MethodPost, admin.LoginPath, `{"secret":"`+apptest.TestAdminSecret+`","name":"Organizer"}`, map[string]string{"Origin": testOrigin})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	return adminClient{app: app, cookie: strings.Split(rec.Header().Get("Set-Cookie"), ";")[0]}
}

func (c adminClient) do(t *testing.T, method, path string, body any, out any) int {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := c.app.Do(method, path, string(raw), map[string]string{"Cookie": c.cookie, "Origin": testOrigin})
	if out != nil && rec.Code < 300 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return rec.Code
}

func (c adminClient) session(t *testing.T, tracks []map[string]any) string {
	t.Helper()
	for _, area := range []string{"frontend", "backend"} {
		if _, err := c.app.FindFirstRecordByFilter("tasks", "task_id = {:id}", map[string]any{"id": area + "-task"}); err != nil {
			apptest.Save(t, c.app, "tasks", map[string]any{"task_id": area + "-task", "title": area, "tier": "easy", "area": area, "active": true})
		}
	}
	var created struct {
		ID string `json:"id"`
	}
	fields := map[string]any{"title": "Roster", "n_tasks": 1, "time_box_min": 30, "tracks": tracks, "track_choice": len(tracks) > 0}
	if status := c.do(t, http.MethodPost, admin.SessionsPath, fields, &created); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("create session: %d", status)
	}
	return created.ID
}

func (c adminClient) importRoster(t *testing.T, sessionID, csv string) admin.ImportResult {
	t.Helper()
	var result admin.ImportResult
	if status := c.do(t, http.MethodPost, "/api/am/admin/sessions/"+sessionID+"/roster", map[string]string{"paste": csv}, &result); status != http.StatusOK {
		t.Fatalf("roster import: %d", status)
	}
	return result
}

func participant(t *testing.T, app *apptest.App, sessionID, email string) *pbcore.Record {
	t.Helper()
	record, err := app.FindFirstRecordByFilter("participants", "session = {:s} && email = {:e}", map[string]any{"s": sessionID, "e": email})
	if err != nil {
		t.Fatalf("participant %s: %v", email, err)
	}
	return record
}

var handlePattern = regexp.MustCompile(`^Participant [0-9A-HJKMNP-TV-Z]{4}$`)

func TestRosterWithoutNamesGetsNeutralStableHandles(t *testing.T) {
	c := loggedIn(t)
	sessionID := c.session(t, nil)
	result := c.importRoster(t, sessionID, "email,display_name\nada.lovelace@example.com\nbob@example.com,\ncarol@example.com,Carol C.\n")
	if result.Added != 3 || len(result.Rejected) != 0 {
		t.Fatalf("import %+v", result)
	}
	ada := participant(t, c.app, sessionID, "ada.lovelace@example.com").GetString("display_name")
	bob := participant(t, c.app, sessionID, "bob@example.com").GetString("display_name")
	if !handlePattern.MatchString(ada) || !handlePattern.MatchString(bob) || ada == bob {
		t.Fatalf("handles %q and %q", ada, bob)
	}
	if strings.Contains(strings.ToLower(ada), "ada") {
		t.Fatalf("handle %q leaks the email", ada)
	}
	if name := participant(t, c.app, sessionID, "carol@example.com").GetString("display_name"); name != "Carol C." {
		t.Fatalf("given name became %q", name)
	}
	c.importRoster(t, sessionID, "ada.lovelace@example.com\n")
	if again := participant(t, c.app, sessionID, "ada.lovelace@example.com").GetString("display_name"); again != ada {
		t.Fatalf("re-import changed the handle from %q to %q", ada, again)
	}
}

func TestRosterRejectsUnknownTracksPerRow(t *testing.T) {
	c := loggedIn(t)
	sessionID := c.session(t, []map[string]any{{"key": "fe", "area": []string{"frontend"}}, {"key": "be", "area": []string{"backend"}}})
	result := c.importRoster(t, sessionID, "email,display_name,track\nada@example.com,Ada,be\nbob@example.com,Bob,backend\ncarol@example.com,Carol,\n")
	if result.Added != 2 || len(result.Rejected) != 1 {
		t.Fatalf("import %+v", result)
	}
	rejected := result.Rejected[0]
	if rejected.Line != 3 || rejected.Reason != `unknown track "backend": use one of fe, be` {
		t.Fatalf("rejected %+v", rejected)
	}
	if _, err := c.app.FindFirstRecordByFilter("participants", "email = 'bob@example.com'"); err == nil {
		t.Fatal("row with an unknown track was stored")
	}
	if track := participant(t, c.app, sessionID, "ada@example.com").GetString("track"); track != "be" {
		t.Fatalf("track %q", track)
	}
	noTracks := c.session(t, nil)
	if result := c.importRoster(t, noTracks, "dan@example.com,Dan,fe\n"); len(result.Rejected) != 1 || !strings.Contains(result.Rejected[0].Reason, "no tracks") {
		t.Fatalf("import into a session without tracks %+v", result)
	}
}

func TestDeviceRevokeKillsOutstandingLinkCodes(t *testing.T) {
	c := loggedIn(t)
	a := apptest.NewAssignment(t, c.app, "revoke")
	token, err := api.IssueDevice(c.app, a.Participant.Id, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	rec := c.app.Do(http.MethodPost, "/api/am/link", "", map[string]string{"Authorization": "Bearer " + token})
	var link struct {
		LinkCode string `json:"link_code"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &link) != nil {
		t.Fatalf("link: %d %s", rec.Code, rec.Body.String())
	}
	device, err := c.app.FindFirstRecordByFilter("devices", "participant = {:p}", map[string]any{"p": a.Participant.Id})
	if err != nil {
		t.Fatal(err)
	}
	if status := c.do(t, http.MethodPost, "/api/am/admin/devices/"+device.Id+"/revoke", nil, nil); status != http.StatusOK {
		t.Fatalf("revoke: %d", status)
	}
	claim := c.app.Do(http.MethodPost, "/api/am/link/claim", `{"code":"`+link.LinkCode+`","device_name":"desktop"}`, nil)
	if claim.Code != http.StatusGone {
		t.Fatalf("claim after revoke answered %d", claim.Code)
	}
}
