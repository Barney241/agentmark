package api_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/toolchain"
)

func setRequires(t *testing.T, app *apptest.App, taskID string, specs ...string) {
	t.Helper()
	record, err := app.FindFirstRecordByData("tasks", "task_id", taskID)
	if err != nil {
		t.Fatal(err)
	}
	record.Set("requires", specs)
	if err := app.Save(record); err != nil {
		t.Fatal(err)
	}
}

func requirementStrings(t *testing.T, app *apptest.App, session map[string]any) []string {
	t.Helper()
	record := apptest.Save(t, app, "sessions", session)
	requirements, err := api.SessionRequirements(app, record)
	if err != nil {
		t.Fatal(err)
	}
	return toolchain.Strings(requirements)
}

func TestSessionRequirementsFallBackToTheDefaultsWhenNoTaskDeclaresAny(t *testing.T) {
	app, _ := seedTasks(t)
	got := requirementStrings(t, app, map[string]any{"code": "NONE-0001", "status": "open", "n_tasks": 2, "seed": "s"})
	if !slices.Equal(got, []string{"git", "go>=1.27", "node>=22.13", "corepack"}) {
		t.Fatalf("requirements = %v", got)
	}
}

func TestSessionRequirementsAreTheUnionOverWhatAssignmentCanPick(t *testing.T) {
	app, ids := seedTasks(t)
	setRequires(t, app, "auth-a", "go>=1.27")
	setRequires(t, app, "auth-b", "go>=1.28", "sqlite3")
	setRequires(t, app, "ui-a", "node>=22.13", "corepack")
	setRequires(t, app, "ui-b", "node>=24")
	backend := requirementStrings(t, app, map[string]any{
		"code": "BACK-0001", "status": "open", "n_tasks": 2, "seed": "s",
		"tier_mix": map[string]int{"easy": 1, "medium": 1}, "tag_filter": map[string][]string{"area": {"backend"}},
	})
	if !slices.Equal(backend, []string{"git", "go>=1.28", "sqlite3"}) {
		t.Fatalf("backend session = %v", backend)
	}
	tracks := requirementStrings(t, app, map[string]any{
		"code": "TRAK-0001", "status": "open", "n_tasks": 1, "seed": "s", "track_choice": true,
		"tier_mix": map[string]int{"medium": 1},
		"tracks":   []map[string]any{{"key": "be", "area": []string{"backend"}}, {"key": "fe", "area": []string{"frontend"}}},
	})
	if !slices.Equal(tracks, []string{"git", "go>=1.28", "sqlite3", "node>=24"}) {
		t.Fatalf("track session = %v", tracks)
	}
	pool := requirementStrings(t, app, map[string]any{
		"code": "POOL-0001", "status": "open", "n_tasks": 5, "seed": "s", "task_pool": []string{ids["ui-a"], ids["ui-b"]},
	})
	if !slices.Equal(sorted(pool), []string{"corepack", "git", "node>=24"}) {
		t.Fatalf("an unsatisfiable pool falls back to its eligible tasks: %v", pool)
	}
}

func sorted(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return out
}

func TestRequirementsAreServedForDraftSessionsSoAttendeesCanPrepareEarly(t *testing.T) {
	app, _ := seedTasks(t)
	setRequires(t, app, "auth-a", "go>=1.27")
	apptest.Save(t, app, "sessions", map[string]any{
		"code": "SHUT-0001", "title": "Private workshop", "status": "draft", "n_tasks": 1, "seed": "s",
		"tier_mix": map[string]int{"easy": 1}, "tag_filter": map[string][]string{"area": {"backend"}}, "public_board": false,
	})
	rec := app.Do(http.MethodGet, "/api/am/requirements/shut-0001", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, secret := range []string{"auth-a", "auth-b", "ui-a", "Private workshop", "task_id", "title"} {
		if strings.Contains(body, secret) {
			t.Fatalf("requirements leak %q: %s", secret, body)
		}
	}
	var got api.RequirementsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Requirements) != 2 || got.Requirements[1].Tool != "go" || got.Requirements[1].MacOS[0].Command != "brew install go" {
		t.Fatalf("requirements = %+v", got.Requirements)
	}
	if !slices.Equal(got.Agents, []string{"Claude Code", "Codex", "Cursor"}) {
		t.Fatalf("agents = %v", got.Agents)
	}
	if unknown := app.Do(http.MethodGet, "/api/am/requirements/NOPE-0000", "", nil); unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown code answered %d", unknown.Code)
	}
	if defaults := app.Do(http.MethodGet, "/api/am/requirements", "", nil); defaults.Code != http.StatusOK || !strings.Contains(defaults.Body.String(), `"node"`) {
		t.Fatalf("defaults answered %d %s", defaults.Code, defaults.Body.String())
	}
}

func TestRequirementsAreGoneOnceTheSessionCloses(t *testing.T) {
	app, _ := seedTasks(t)
	for code, status := range map[string]string{"OPEN-0001": "open", "DONE-0001": "closed", "ARCH-0001": "archived"} {
		apptest.Save(t, app, "sessions", map[string]any{"code": code, "status": status, "n_tasks": 1, "seed": "s"})
	}
	if open := app.Do(http.MethodGet, "/api/am/requirements/OPEN-0001", "", nil); open.Code != http.StatusOK {
		t.Fatalf("open session answered %d", open.Code)
	}
	for _, code := range []string{"DONE-0001", "ARCH-0001"} {
		rec := app.Do(http.MethodGet, "/api/am/requirements/"+code, "", nil)
		if rec.Code != http.StatusGone || !strings.Contains(rec.Body.String(), api.ErrSessionClosed) {
			t.Fatalf("%s answered %d %s", code, rec.Code, rec.Body.String())
		}
	}
}
