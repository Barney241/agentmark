package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/model"
)

const requestIP = "192.0.2.1"

func linkCodeFor(t *testing.T, app *apptest.App, participantID string) string {
	t.Helper()
	token, err := api.IssueDevice(app, participantID, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	rec := app.Do(http.MethodPost, "/api/am/link", "", map[string]string{"Authorization": "Bearer " + token})
	if rec.Code != http.StatusOK {
		t.Fatalf("link: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		LinkCode string `json:"link_code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.LinkCode
}

func claim(app *apptest.App, code string) int {
	return app.Do(http.MethodPost, "/api/am/link/claim", `{"code":"`+code+`","device_name":"desktop"}`, nil).Code
}

func TestLinkCodesDieWithRevokeResetAndDelete(t *testing.T) {
	cases := map[string]func(app *apptest.App, participantID string) error{
		"revoke devices": func(app *apptest.App, id string) error { return api.RevokeDevices(app, id) },
		"reset": func(app *apptest.App, id string) error {
			_, err := api.ResetParticipant(app, id)
			return err
		},
		"delete": func(app *apptest.App, id string) error {
			_, err := api.Tombstone(app, id)
			return err
		},
	}
	for name, invalidate := range cases {
		t.Run(name, func(t *testing.T) {
			app := apptest.New(t, apptest.Config(t, nil))
			a := apptest.NewAssignment(t, app, "link")
			code := linkCodeFor(t, app, a.Participant.Id)
			if err := invalidate(app, a.Participant.Id); err != nil {
				t.Fatal(err)
			}
			if status := claim(app, code); status != http.StatusGone {
				t.Fatalf("claim after %s answered %d", name, status)
			}
		})
	}
}

func TestLinkCodeStillWorksWithoutRevoke(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	a := apptest.NewAssignment(t, app, "link")
	if status := claim(app, linkCodeFor(t, app, a.Participant.Id)); status != http.StatusOK {
		t.Fatalf("claim answered %d", status)
	}
}

func TestLinkClaimFailuresAreCappedPerIP(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	a := apptest.NewAssignment(t, app, "link")
	code := linkCodeFor(t, app, a.Participant.Id)
	for range api.LinkFailureLimit {
		if err := api.RecordFailure(app, model.AuthFailureLink, api.Hash(requestIP+"|link")); err != nil {
			t.Fatal(err)
		}
	}
	rec := app.Do(http.MethodPost, "/api/am/link/claim", `{"code":"`+code+`","device_name":"desktop"}`, nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("claim after %d failures answered %d %s", api.LinkFailureLimit, rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] != "rate_limited" {
		t.Fatalf("body %s", rec.Body.String())
	}
}
