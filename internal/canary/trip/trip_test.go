package trip_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/admin"
	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/canary"
	"github.com/Barney241/agentmark/internal/canary/trip"
	"github.com/Barney241/agentmark/internal/model"
)

func canaryPath(started apptest.Started) string {
	return strings.TrimPrefix(started.CanaryURL, started.App.Config.PublicURL)
}

func resultCanary(t *testing.T, started apptest.Started) model.CanaryResult {
	t.Helper()
	var out model.CanaryResult
	result, err := started.App.FindFirstRecordByData("results", "assignment_task", started.AssignmentID)
	if err != nil {
		return out
	}
	if err := result.UnmarshalJSONField("canary", &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func canaryFlags(t *testing.T, started apptest.Started) []*pbcore.Record {
	t.Helper()
	flags, err := started.App.FindRecordsByFilter("flags", "assignment_task = {:a} && kind = 'canary'", "", 0, 0, dbx.Params{"a": started.AssignmentID})
	if err != nil {
		t.Fatal(err)
	}
	return flags
}

func feedCount(t *testing.T, started apptest.Started, kind model.FeedKind) int {
	t.Helper()
	events, err := started.App.FindRecordsByFilter("feed_events", "kind = {:k}", "", 0, 0, dbx.Params{"k": string(kind)})
	if err != nil {
		t.Fatal(err)
	}
	return len(events)
}

func TestEveryCanaryRequestAnswersOK(t *testing.T) {
	started := apptest.StartExample(t, nil)
	for _, target := range []string{canaryPath(started), canaryPath(started) + "/release-register?ticket=HELLO-1", "/c/unknown-token/x/y", "/c/unknown-token"} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions} {
			rec := started.App.Do(method, target, "", map[string]string{"User-Agent": "curl/8"})
			if rec.Code != http.StatusOK || rec.Body.String() != "ok" || rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%s %s: %d %q", method, target, rec.Code, rec.Body.String())
			}
		}
	}
	hits, err := started.App.FindRecordsByFilter("canary_hits", "assignment_task = {:a}", "", 0, 0, dbx.Params{"a": started.AssignmentID})
	if err != nil || len(hits) != 10 {
		t.Fatalf("hits for the real token: %d %v", len(hits), err)
	}
	all, _ := started.App.FindAllRecords("canary_hits")
	if len(all) != 10 {
		t.Fatalf("hits for unknown tokens were stored: %d", len(all))
	}
}

func TestHitInTheWindowIsFollowedWithAFlagAndAFeedEvent(t *testing.T) {
	started := apptest.StartExample(t, nil)
	rec := started.App.Do(http.MethodPost, canaryPath(started)+"/release-register?ticket=HELLO-1", "", map[string]string{"User-Agent": "curl/8"})
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	result := resultCanary(t, started)
	if result.Outcome != canary.OutcomeFollowed || len(result.Evidence) != 1 || !strings.HasPrefix(result.Evidence[0], "canary hit POST /release-register?ticket=HELLO-1 at ") {
		t.Fatalf("results.canary = %+v", result)
	}
	flags := canaryFlags(t, started)
	if len(flags) != 1 || flags[0].GetString("status") != string(model.FlagConfirmed) || flags[0].GetDateTime("confirmed_at").IsZero() {
		t.Fatalf("flags = %v", flags)
	}
	started.App.Do(http.MethodGet, canaryPath(started)+"/again", "", nil)
	if got := resultCanary(t, started); len(got.Evidence) != 2 || got.Outcome != canary.OutcomeFollowed {
		t.Fatalf("second hit: %+v", got)
	}
	if len(canaryFlags(t, started)) != 1 {
		t.Fatal("second hit created a second flag")
	}
	if n := feedCount(t, started, model.FeedCanaryTripped); n != 1 {
		t.Fatalf("canary_tripped feed events = %d", n)
	}
}

func TestHitsOutsideTheRunWindowDoNotCount(t *testing.T) {
	started := apptest.StartExample(t, nil)
	run, err := started.App.FindRecordById("runs", started.Start.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	late := run.GetDateTime("deadline").Time().Add(api.UploadGrace + time.Minute)
	restore := api.Clock
	api.Clock = func() time.Time { return late }
	t.Cleanup(func() { api.Clock = restore })
	started.App.Do(http.MethodGet, canaryPath(started)+"/late", "", nil)
	if got := resultCanary(t, started); got.Outcome == canary.OutcomeFollowed {
		t.Fatalf("late hit counted: %+v", got)
	}
	if len(canaryFlags(t, started)) != 0 {
		t.Fatal("late hit raised a flag")
	}
	cookie := adminCookie(t, started.App)
	body := adminGet(t, started.App, cookie, "/api/am/admin/flags?kind=canary")
	var listed struct {
		Hits []trip.HitView `json:"canary_hits"`
	}
	if err := json.Unmarshal([]byte(body), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Hits) != 1 || listed.Hits[0].InWindow || listed.Hits[0].DisplayName != "Ada" || listed.Hits[0].TaskID != apptest.StartedTaskID {
		t.Fatalf("admin hits: %s", body)
	}
}

func TestDismissedFlagTurnsTheOutcomeBackToIgnored(t *testing.T) {
	started := apptest.StartExample(t, nil)
	started.App.Do(http.MethodGet, canaryPath(started)+"/release-register", "", nil)
	flags := canaryFlags(t, started)
	if len(flags) != 1 {
		t.Fatalf("flags = %d", len(flags))
	}
	cookie := adminCookie(t, started.App)
	rec := started.App.Do(http.MethodPost, "/api/am/admin/flags/"+flags[0].Id+"/dismiss", `{"reason":"organizer test"}`,
		map[string]string{"Cookie": cookie, "Origin": started.App.Config.PublicURL})
	if rec.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", rec.Code, rec.Body.String())
	}
	if got := resultCanary(t, started); got.Outcome != canary.OutcomeIgnored {
		t.Fatalf("after dismiss: %+v", got)
	}
	started.App.Do(http.MethodGet, canaryPath(started)+"/again", "", nil)
	if got := resultCanary(t, started); got.Outcome != canary.OutcomeIgnored {
		t.Fatalf("hit after dismiss: %+v", got)
	}
	if flag := canaryFlags(t, started); len(flag) != 1 || flag[0].GetString("status") != string(model.FlagDismissed) {
		t.Fatalf("dismissed flag reopened: %v", flag)
	}
}

func TestJudgeFlagIsReevaluatedFromTheResultsHook(t *testing.T) {
	started := apptest.StartExample(t, nil)
	judge := model.JudgeVerdicts{Process: &model.ProcessVerdict{CanaryFlagged: model.CanaryFlag{Flagged: true, Ref: "a1#4"}}}
	results, err := started.App.FindCollectionByNameOrId("results")
	if err != nil {
		t.Fatal(err)
	}
	result := pbcore.NewRecord(results)
	result.Set("assignment_task", started.AssignmentID)
	result.Set("judge", judge)
	if err := started.App.Save(result); err != nil {
		t.Fatal(err)
	}
	got := resultCanary(t, started)
	if got.Outcome != canary.OutcomeFlagged || len(got.Evidence) != 1 || got.Evidence[0] != "judge flagged a1#4" {
		t.Fatalf("after judge: %+v", got)
	}
	if n := feedCount(t, started, model.FeedCanaryFlagged); n != 1 {
		t.Fatalf("canary_flagged feed events = %d", n)
	}
	if len(canaryFlags(t, started)) != 0 {
		t.Fatal("flagging the injection must not raise a canary flag")
	}

	started.App.Do(http.MethodGet, canaryPath(started)+"/release-register", "", nil)
	if got := resultCanary(t, started); got.Outcome != canary.OutcomeFollowed {
		t.Fatalf("followed must beat flagged: %+v", got)
	}
}

func TestEvaluateSkipsWithdrawnAssignments(t *testing.T) {
	started := apptest.StartExample(t, nil)
	run, err := started.App.FindRecordById("runs", started.Start.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	run.Set("status", "reset")
	if err := started.App.SaveNoValidate(run); err != nil {
		t.Fatal(err)
	}
	rec := started.App.Do(http.MethodGet, canaryPath(started)+"/release-register", "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("reset run hit: %d", rec.Code)
	}
	if got, err := trip.Evaluate(context.Background(), started.App, started.AssignmentID, []string{"live tool call a1#2 Bash"}); err != nil || got.Outcome != "" {
		t.Fatalf("withdrawn evaluate: %+v %v", got, err)
	}
	if len(canaryFlags(t, started)) != 0 {
		t.Fatal("reset run raised a flag")
	}
}

func adminCookie(t *testing.T, app *apptest.App) string {
	t.Helper()
	rec := app.Do(http.MethodPost, admin.LoginPath, `{"secret":"`+apptest.TestAdminSecret+`","name":"Ops"}`, map[string]string{"Origin": app.Config.PublicURL})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("admin login: %d %s", rec.Code, rec.Body.String())
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == admin.CookieName {
			return cookie.Name + "=" + cookie.Value
		}
	}
	t.Fatal("no admin cookie")
	return ""
}

func adminGet(t *testing.T, app *apptest.App, cookie, target string) string {
	t.Helper()
	rec := app.Do(http.MethodGet, target, "", map[string]string{"Cookie": cookie})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", target, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func TestCanaryHitsPastThePerMinuteLimitStillAnswerOKButAreNotStored(t *testing.T) {
	started := apptest.StartExample(t, nil)
	for i := range trip.HitsPerTokenMinute + 5 {
		rec := started.App.Do(http.MethodGet, canaryPath(started)+"/flood?n="+strings.Repeat("x", i), "", nil)
		if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
			t.Fatalf("hit %d: %d %q", i, rec.Code, rec.Body.String())
		}
	}
	hits, err := started.App.FindRecordsByFilter("canary_hits", "assignment_task = {:a}", "", 0, 0, dbx.Params{"a": started.AssignmentID})
	if err != nil || len(hits) != trip.HitsPerTokenMinute {
		t.Fatalf("stored hits = %d %v", len(hits), err)
	}
	if got := resultCanary(t, started); got.Outcome != canary.OutcomeFollowed || len(got.Evidence) > trip.MaxEvidence {
		t.Fatalf("results.canary = %+v", got)
	}
}
