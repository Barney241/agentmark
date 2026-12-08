package web_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/admin"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/web"
	webfiles "github.com/Barney241/agentmark/web"
)

func newSite(t *testing.T, env map[string]string) *apptest.App {
	t.Helper()
	return apptest.New(t, apptest.Config(t, env))
}

func htmlGet(app *apptest.App, target string) *http.Response {
	return app.Do(http.MethodGet, target, "", map[string]string{"Accept": "text/html"}).Result()
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	app := newSite(t, nil)
	apptest.Save(t, app, "sessions", map[string]any{"code": "HEAD-0001", "status": "open", "n_tasks": 1, "public_board": true, "title": "Headers"})
	for _, target := range []string{"/", "/tasks", "/s/HEAD-0001", "/s/NOPE-0000", "/join", "/join/HEAD-0001", "/r/missing", "/static/js/pages/board.js", "/static/css/app.css", "/api/health", "/api/am/board/HEAD-0001", "/api/am/board/NOPE-0000", "/definitely/not/here", "/admin"} {
		res := htmlGet(app, target)
		if got := res.Header.Get("Content-Security-Policy"); got != web.ContentSecurityPolicy {
			t.Errorf("%s: Content-Security-Policy = %q", target, got)
		}
		if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", target, got)
		}
	}
}

func TestPocketBaseDashboardKeepsItsOwnPolicy(t *testing.T) {
	app := newSite(t, nil)
	res := htmlGet(app, "/_/")
	if got := res.Header.Get("Content-Security-Policy"); got != "" {
		t.Fatalf("/_/ got Content-Security-Policy %q; the PocketBase dashboard needs inline scripts", got)
	}
	if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("/_/ X-Content-Type-Options = %q", got)
	}
}

func TestStaticScriptsAreServedAsJavaScript(t *testing.T) {
	app := newSite(t, nil)
	for _, target := range []string{"/static/js/pages/board.js", "/static/js/theme.js", "/static/vendor/pocketbase.es.mjs"} {
		res := htmlGet(app, target)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", target, res.StatusCode)
		}
		if got := res.Header.Get("Content-Type"); !strings.Contains(got, "javascript") {
			t.Errorf("%s: Content-Type = %q", target, got)
		}
	}
}

func TestPagesLoadAssetsFromVersionedAddresses(t *testing.T) {
	app := newSite(t, nil)
	version := webfiles.AssetVersion()
	body := app.Do(http.MethodGet, "/join", "", map[string]string{"Accept": "text/html"}).Body.String()
	for _, want := range []string{"/assets/" + version + "/css/app.css", "/assets/" + version + "/js/theme.js", "/assets/" + version + "/js/pages/join.js"} {
		if !strings.Contains(body, want) {
			t.Errorf("join page lacks %s", want)
		}
	}
	if strings.Contains(body, `"/static/`) {
		t.Error("join page still loads an unversioned /static/ address")
	}
	current := htmlGet(app, "/assets/"+version+"/js/pages/join.js")
	if current.StatusCode != http.StatusOK || !strings.Contains(current.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("current asset: status %d, Cache-Control %q", current.StatusCode, current.Header.Get("Cache-Control"))
	}
	stale := htmlGet(app, "/assets/000000000000/js/pages/join.js")
	if stale.StatusCode != http.StatusOK || strings.Contains(stale.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("old version address: status %d, Cache-Control %q", stale.StatusCode, stale.Header.Get("Cache-Control"))
	}
}

func TestBoardMetaHidesPrivateBoards(t *testing.T) {
	app := newSite(t, nil)
	apptest.Save(t, app, "sessions", map[string]any{"code": "OPEN-0001", "status": "open", "n_tasks": 3, "time_box_min": 75, "public_board": true, "title": "Open board"})
	apptest.Save(t, app, "sessions", map[string]any{"code": "SHUT-0001", "status": "open", "n_tasks": 3, "public_board": false, "title": "Team only"})

	public := app.Do(http.MethodGet, "/api/am/board/open-0001", "", nil)
	if public.Code != http.StatusOK {
		t.Fatalf("public board: status %d", public.Code)
	}
	var meta web.BoardMeta
	if err := json.Unmarshal(public.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Session.Code != "OPEN-0001" || meta.Session.NTasks != 3 || meta.Session.TimeBoxMin != 75 || meta.ServerNow == "" {
		t.Fatalf("public board meta = %+v", meta)
	}

	private := app.Do(http.MethodGet, "/api/am/board/SHUT-0001", "", nil)
	var body map[string]any
	if err := json.Unmarshal(private.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if private.Code != http.StatusOK || len(body) != 2 || body["private"] != true || body["title"] != "Team only" {
		t.Fatalf("private board: status %d body %v", private.Code, body)
	}

	if unknown := app.Do(http.MethodGet, "/api/am/board/NOPE-0000", "", nil); unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown board: status %d", unknown.Code)
	}
}

func TestSessionPagesReturnNotFoundForUnknownCodes(t *testing.T) {
	app := newSite(t, nil)
	for _, target := range []string{"/s/NOPE-0000", "/s/NOPE-0000/projector"} {
		if res := htmlGet(app, target); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status %d", target, res.StatusCode)
		}
	}
}

func TestJoinPagePrefillsTheCodeFromTheAddress(t *testing.T) {
	app := newSite(t, nil)
	cases := map[string]string{
		"/join":                     `<meta name="am:code" content="">`,
		"/join/brno-7k2q":           `<meta name="am:code" content="BRNO-7K2Q">`,
		"/join/NOPE-0000":           `<meta name="am:code" content="NOPE-0000">`,
		"/join/%22%3E%3Cscript%3Ex": `<meta name="am:code" content="SCRIPTX">`,
	}
	for target, want := range cases {
		rec := app.Do(http.MethodGet, target, "", map[string]string{"Accept": "text/html"})
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status %d", target, rec.Code)
			continue
		}
		if page := rec.Body.String(); !strings.Contains(page, want) {
			t.Errorf("%s: page lacks %s", target, want)
		}
	}
}

func TestReportPageStatusAndEscaping(t *testing.T) {
	app := newSite(t, nil)
	doc := map[string]any{"participant": `<script>alert(1)</script>"`, "total": 81.5, "rank": 2, "of": 9, "session": map[string]any{"title": "Brno & friends"}}
	live := apptest.Save(t, app, "reports", map[string]any{"doc": doc, "status": "final"})
	gone := apptest.Save(t, app, "reports", map[string]any{"doc": doc, "status": "final", "deleted": true})

	if res := htmlGet(app, "/r/doesnotexist000"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("missing report: status %d", res.StatusCode)
	}
	if res := htmlGet(app, "/r/"+gone.Id); res.StatusCode != http.StatusGone {
		t.Fatalf("deleted report: status %d", res.StatusCode)
	}
	rec := app.Do(http.MethodGet, "/r/"+live.Id, "", map[string]string{"Accept": "text/html"})
	if rec.Code != http.StatusOK {
		t.Fatalf("report: status %d", rec.Code)
	}
	page := rec.Body.String()
	if strings.Contains(page, "<script>alert(1)</script>") {
		t.Fatal("participant name rendered unescaped")
	}
	for _, want := range []string{`property="og:title"`, "scored 81.5", "Rank 2 of 9", "/r/" + live.Id} {
		if !strings.Contains(page, want) {
			t.Errorf("report page missing %q", want)
		}
	}
}

func TestAdminPagesRequireSignIn(t *testing.T) {
	app := newSite(t, nil)
	res := htmlGet(app, "/admin/flags")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/admin/login" {
		t.Fatalf("signed out: status %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	if res := htmlGet(app, "/admin/login"); res.StatusCode != http.StatusOK {
		t.Fatalf("login page: status %d", res.StatusCode)
	}
	forged := app.Do(http.MethodGet, "/admin/flags", "", map[string]string{"Accept": "text/html", "Cookie": web.AdminCookie + "=forged"})
	if forged.Code != http.StatusSeeOther || forged.Header().Get("Location") != "/admin/login" {
		t.Fatalf("forged cookie: status %d location %q", forged.Code, forged.Header().Get("Location"))
	}
	login := app.Do(http.MethodPost, admin.LoginPath, `{"secret":"`+apptest.TestAdminSecret+`","name":"Organizer"}`, map[string]string{
		"Content-Type": "application/json", "Origin": "http://localhost:8090",
	})
	if login.Code != http.StatusNoContent {
		t.Fatalf("login: %d %s", login.Code, login.Body.String())
	}
	cookie := strings.Split(login.Header().Get("Set-Cookie"), ";")[0]
	signedIn := app.Do(http.MethodGet, "/admin/flags", "", map[string]string{"Accept": "text/html", "Cookie": cookie})
	if signedIn.Code != http.StatusOK {
		t.Fatalf("signed in: status %d", signedIn.Code)
	}
}

func TestAdminPagesAreHiddenWhenAdminIsDisabled(t *testing.T) {
	app := newSite(t, map[string]string{"AGENTMARK_ADMIN_SECRET": ""})
	for _, target := range []string{"/admin", "/admin/login", "/admin/flags"} {
		res := htmlGet(app, target)
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status %d", target, res.StatusCode)
		}
	}
}

func TestEveryPageShipsUnderTheScriptBudget(t *testing.T) {
	sizes, err := webfiles.PageScriptBytes()
	if err != nil {
		t.Fatal(err)
	}
	if len(sizes) < 15 {
		t.Fatalf("found %d page scripts, expected every public and admin page", len(sizes))
	}
	for page, size := range sizes {
		if size > webfiles.ScriptBudgetBytes {
			t.Errorf("%s ships %d bytes of JavaScript, budget %d", page, size, webfiles.ScriptBudgetBytes)
		}
	}
}

func TestNothingLoadsFromAnotherOrigin(t *testing.T) {
	found, err := webfiles.ExternalReferences()
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range found {
		t.Errorf("loads from another origin: %s", ref)
	}
}
