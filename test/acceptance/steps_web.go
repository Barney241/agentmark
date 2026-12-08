package acceptance

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path"
	"regexp"
	"strings"

	"github.com/cucumber/godog"
	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/guide"
	"github.com/Barney241/agentmark/internal/web"
	webfiles "github.com/Barney241/agentmark/web"
)

const notAutomated = "not automated yet: needs a chromedp step in test/browser; covered only by the PR screenshots"

func partlyInChrome(test, checked, open string) string {
	return "partly checked in Chrome by test/browser " + test + " (" + checked + "); not automated: " + open
}

type webWorld struct {
	session *pbcore.Record
	report  *pbcore.Record
	page    *httptest.ResponseRecorder
	meta    *httptest.ResponseRecorder
}

func (w *world) web() *webWorld {
	if w.site == nil {
		w.site = &webWorld{}
	}
	return w.site
}

func (w *world) registerWeb(sc *godog.ScenarioContext) {
	sc.Step(`^session "([^"]*)" with public_board true and (\d+) joined participants$`, w.publicSessionWithParticipants)
	sc.Step(`^public_board is false$`, w.boardIsPrivate)
	sc.Step(`^an anonymous visitor opens "([^"]*)"$`, w.openPage)
	sc.Step(`^they see "This leaderboard is private"$`, w.seesPrivateBoard)
	sc.Step(`^a PB realtime subscription to board_rows for that session receives nothing$`, w.boardRowsHiddenFromAnonymous)
	sc.Step(`^I open "([^"]*)"$`, w.openPage)
	sc.Step(`^I see a friendly not-found page$`, w.seesFriendlyNotFound)
	sc.Step(`^the page carries the join code "([^"]*)" and the server's public URL for the join form$`, w.joinPageCarriesCode)
	sc.Step(`^it lists six numbered steps: get your tools ready, install and join, start when the organizer says go, work on each task with your agent, submit each task, see your result$`, w.joinPageListsSteps)
	sc.Step(`^"GET /api/am/requirements" lists git, go, node and corepack with macOS and Linux install steps$`, w.defaultRequirementsServed)
	sc.Step(`^the tools step shows the session's list with a macOS or Linux switch that defaults to the browser's system$`, pendingUntil(checkedInChrome("TestJoinPageWalksThroughTheStepsWithTheSessionsTools", "the session's tools, the OS switch and no sideways scroll at 375px")))
	sc.Step(`^"GET ([^"]*)" answers (\d+)$`, w.getAnswers)
	sc.Step(`^once I enter my name it shows the one-line install command and the "agentmark join --name" command, each with a Copy button$`, pendingUntil(checkedInChrome("TestJoinPageQuotesTheNameForTheShell", "both commands appear once the code and name are filled")))
	sc.Step(`^I open "([^"]*)" and enter the name "([^"]*)"$`, pendingUntil(checkedInChrome("TestJoinPageQuotesTheNameForTheShell", "typing the code and a name with a quote")))
	sc.Step(`^the install command ends with "([^"]*)"$`, pendingUntil(checkedInChrome("TestJoinPageQuotesTheNameForTheShell", "exact install and join command text")))
	sc.Step(`^a POSIX shell reads the name as one argument and runs none of it$`, pendingUntil(checkedInChrome("TestJoinPageQuotesTheNameForTheShell", "sh parses the copied command")))
	sc.Step(`^the page says "We can't find that code" and shows no command$`, pendingUntil(checkedInChrome("TestJoinPageSaysWhenTheCodeIsUnknown", "status text and hidden command")))
	sc.Step(`^board_rows and feed_events contain display names, task ids, scores, costs and badges only$`, w.boardCollectionsArePublicShaped)
	sc.Step(`^no email, token, path or transcript text$`, w.boardCollectionsHoldNoPrivateFields)

	sc.Step(`^Ada's run has report slug "([^"]*)"$`, w.reportWithSlug)
	sc.Step(`^anyone opens "([^"]*)"$`, w.openPage)
	sc.Step(`^they see Ada's report$`, w.seesAdasReport)
	sc.Step(`^listing the reports collection through the PB API returns 403 or an empty list$`, w.reportsNotListable)
	sc.Step(`^Ada deleted her data$`, w.reportDeleted)
	sc.Step(`^the URL shows "([^"]*)"$`, w.reportURLShows)
	sc.Step(`^I see a not-found page with no hint whether the slug ever existed$`, w.notFoundWithoutHint)
	sc.Step(`^Ada's display name is "([^"]*)"$`, w.displayNameIs)
	sc.Step(`^the report and board show it as literal text and the page's CSP is "([^"]*)"$`, w.literalTextUnderCSP)

	sc.Step(`^all assets are served from the agentmarkd binary via embed\.FS with no CDN, and total JS per page is under 150 KB$`, w.assetsEmbeddedWithinBudget)

	for step, reason := range map[string]string{
		`^I have "([^"]*)" open$`:         partlyInChrome("TestBoardUpdatesInRealtime", "row updates in place without reload", "2 s latency and re-rank animation"),
		`^Ada's task score is published$`: partlyInChrome("TestBoardUpdatesInRealtime", "row updates in place without reload", "2 s latency and re-rank animation"),
		`^her row updates within 2 s via SSE, re-ranks with an animation, and no full page reload happens$`:                partlyInChrome("TestBoardUpdatesInRealtime", "row updates in place without reload", "2 s latency and re-rank animation"),
		`^Ada's tests are done but the judge is still running$`:                                                            notAutomated,
		`^her task in the expanded row shows the partial score marked "In review"$`:                                        notAutomated,
		`^Bob submits, Cara trips the canary, Dan flags the injection and Eve gets a confirmed judge-injection flag$`:      notAutomated,
		`^the feed shows four events newest first with relative times$`:                                                    notAutomated,
		`^my connection drops for 30 s$`:                                                                                   notAutomated,
		`^it reconnects$`:                                                                                                  notAutomated,
		`^the page refetches the board and feed and resumes the subscription$`:                                             notAutomated,
		`^I open "([^"]*)" on a 1920×1080 screen$`:                                                                         notAutomated,
		`^I see the top 10, a countdown to session close, the feed ticker, and big type readable from the back of a room$`: notAutomated,
		`^no interactive controls$`:                                                                                        notAutomated,
		`^I open "([^"]*)" with the OS in dark mode$`:                                                                      partlyInChrome("TestThemeToggleSwitchesAndSurvivesReload", "dark theme from the OS, toggle to light, localStorage", "only the board page is toggled"),
		`^the page renders in the dark theme$`:                                                                             partlyInChrome("TestThemeToggleSwitchesAndSurvivesReload", "dark theme from the OS, toggle to light, localStorage", "only the board page is toggled"),
		`^the theme toggle switches to light and is remembered in localStorage$`:                                           partlyInChrome("TestThemeToggleSwitchesAndSurvivesReload", "dark theme from the OS, toggle to light, localStorage", "only the board page is toggled"),
		`^I open "([^"]*)" at 375 px width$`:                                                                               partlyInChrome("TestPagesFitAPhoneWithoutSideScroll", "no horizontal scroll on every page", "stacked table cards and chart resize"),
		`^nothing scrolls horizontally, tables become stacked cards and charts resize$`:                                    partlyInChrome("TestPagesFitAPhoneWithoutSideScroll", "no horizontal scroll on every page", "stacked table cards and chart resize"),
		`^I see what agentmark measures in one sentence, a join form that continues to the join page, a secondary form to follow a leaderboard, how each task is scored, and a link to the task registry$`: notAutomated,
		`^each row shows rank, display name, one status signal, total and cost, with a live marker while agents run$`:                                                                                      notAutomated,
		`^selecting a row with a click or Enter expands its per-task statuses and scores, plain-language notes for its badges, and active agents$`:                                                         partlyInChrome("TestBoardRowExpandsFromTheKeyboard", "Enter expands and collapses the first row", "detail contents"),
		`^expanded rows stay expanded when realtime updates arrive$`:                                                                                                                                       notAutomated,
		`^the header shows session title, time remaining, participants joined/started/finished, and median cost$`:                                                                                          notAutomated,
		`^a session with no participants yet$`: notAutomated,
		`^the leaderboard says "No one has joined yet" and shows the join link "<host>/join/<CODE>" with a Copy button$`: notAutomated,
		`^a report with no graded task yet$`:                                                                                           notAutomated,
		`^it says "Grading starts when you submit your first task"$`:                                                                   notAutomated,
		`^pages show skeleton rows while the first fetch is in flight, never a blank screen$`:                                          notAutomated,
		`^the server is unreachable$`:                                                                                                  notAutomated,
		`^the page shows "Reconnecting…" and keeps the last data visible$`:                                                             notAutomated,
		`^all pages pass axe-core with no serious violations, charts have text alternatives, and every control is keyboard reachable$`: partlyInChrome("TestPagesAreAccessible and TestKeyboardReachesSkipLinkAndMain", "axe-core on every page in both themes, skip link", "chart text alternatives and a full Tab walk"),
		`^the report shows display name, session title, total score, rank of N, status \(live, partial, final\) and share button$`:     notAutomated,
		`^the report opens with the total, rank and one summary sentence, then up to three key takeaways drawn from the scores and findings, then one summary card per task with its details behind a disclosure, then cost and context charts behind tabs$`: notAutomated,
		`^each task card shows title, area, tier, status, total, a breakdown bar of correctness/quality/process/efficiency/context-use, penalties and badges$`:                                                                                               notAutomated,
		`^hidden tests "([^"]*)"$`:               notAutomated,
		`^finding "([^"]*)" with ref "([^"]*)"$`: notAutomated,
		`^it renders as "([^"]*)"$`:              notAutomated,
		`^subagent refs render as "([^"]*)"$`:    notAutomated,
		`^a "What worked / What failed" section lists the judge's setup feedback, e\.g\. "([^"]*)" and "([^"]*)"$`:                                                                                                                 notAutomated,
		`^the report shows cost over time per agent, quality vs cost against session peers \(Ada highlighted\), cost per passing hidden test, peak context per agent vs its window, compactions, cache hit rate and total tokens$`: notAutomated,
		`^parallel attempts, retry loops, tokens per line, max effort on tiny diffs, canary outcome and any injection badge are shown with plain-language explanations$`:                                                           notAutomated,
		`^the report shows an agent activity timeline across tasks with overlap, idle gaps and interrupt latency$`:                                                                                                                 notAutomated,
		`^an unsubmitted task shows "Not submitted · 0 points" with no charts$`:                                                                                                                                                    notAutomated,
		`^the report shows "7/9 passed" and "build failed" or "tests timed out" but never hidden test names or build output$`:                                                                                                      notAutomated,
		`^I click share$`: notAutomated,
		`^the URL is copied and the page has Open Graph tags with name, total and session title$`: notAutomated,
	} {
		sc.Step(step, pendingUntil(reason))
	}
	sc.Step(`^I see cards only for tasks marked public, with title, area, stack, tier, minutes and calibration summary$`, pendingUntil(notAutomated))
	sc.Step(`^Ada just submitted$`, pendingUntil("T4 grading stages and a browser check"))
	sc.Step(`^the task card shows "Rules done, Tests running, AI review queued" and fills in as each stage lands, without reload$`, pendingUntil(notAutomated))
	sc.Step(`^session "([^"]*)" is still running$`, pendingUntil("T4 writes report_id when a session closes"))
	sc.Step(`^board_rows carry no report_id and the board has no report links$`, pendingUntil("T4 writes report_id when a session closes"))
	sc.Step(`^the session closes$`, pendingUntil("T4 writes report_id when a session closes"))
	sc.Step(`^each board row links to its report$`, pendingUntil("T4 writes report_id when a session closes"))
}

func (w *world) publicSessionWithParticipants(code string, joined int) error {
	if err := w.boot(); err != nil {
		return err
	}
	session, err := newRecord(w.app, "sessions", map[string]any{"code": code, "title": "Brno AI Engineering Workshop", "status": "open", "n_tasks": 3, "time_box_min": 75, "public_board": true})
	if err != nil {
		return err
	}
	for i := range joined {
		if _, err := newRecord(w.app, "participants", map[string]any{"session": session.Id, "email": fmt.Sprintf("p%02d@example.com", i), "display_name": fmt.Sprintf("Person %d", i)}); err != nil {
			return err
		}
	}
	if _, err := newRecord(w.app, "board_rows", map[string]any{"session": session.Id, "display_name": "Ada L.", "total": 82.7, "rank": 1}); err != nil {
		return err
	}
	w.web().session = session
	return nil
}

func (w *world) boardIsPrivate() error {
	session := w.web().session
	session.Set("public_board", false)
	return w.app.Save(session)
}

func (w *world) openPage(target string) error {
	if err := w.boot(); err != nil {
		return err
	}
	site := w.web()
	site.page = w.app.Do(http.MethodGet, target, "", map[string]string{"Accept": "text/html"})
	site.meta = nil
	if code, ok := strings.CutPrefix(target, "/s/"); ok {
		code, _, _ = strings.Cut(code, "/")
		site.meta = w.app.Do(http.MethodGet, strings.Replace(web.BoardMetaPath, "{code}", code, 1), "", nil)
	}
	return nil
}

func (w *world) seesPrivateBoard() error {
	site := w.web()
	if site.page.Code != http.StatusOK {
		return fmt.Errorf("board page status %d", site.page.Code)
	}
	var meta map[string]any
	if err := json.Unmarshal(site.meta.Body.Bytes(), &meta); err != nil {
		return err
	}
	if len(meta) != 2 || meta["private"] != true || meta["title"] != site.session.GetString("title") {
		return fmt.Errorf("private board meta exposes %v", meta)
	}
	return nil
}

func (w *world) boardRowsHiddenFromAnonymous() error {
	filter := fmt.Sprintf("?filter=%s", strings.ReplaceAll(fmt.Sprintf("session='%s'", w.web().session.Id), "'", "%27"))
	for _, collection := range []string{"board_rows", "feed_events"} {
		res := w.app.Do(http.MethodGet, "/api/collections/"+collection+"/records"+filter, "", nil)
		if res.Code == http.StatusForbidden {
			continue
		}
		var list struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
			return fmt.Errorf("%s: %w", collection, err)
		}
		if len(list.Items) != 0 {
			return fmt.Errorf("anonymous %s list returned %d rows for a private board", collection, len(list.Items))
		}
	}
	return nil
}

func checkedInChrome(test, checked string) string {
	return "checked in Chrome by test/browser " + test + " (" + checked + ")"
}

func (w *world) joinPageCarriesCode(code string) error {
	page := w.web().page
	if page.Code != http.StatusOK {
		return fmt.Errorf("join page status %d", page.Code)
	}
	body := page.Body.String()
	publicURL := strings.TrimRight(w.env["AGENTMARK_PUBLIC_URL"], "/")
	for _, want := range []string{`<meta name="am:code" content="` + code + `">`, `<meta name="am:public-url" content="` + publicURL + `">`, "/assets/" + webfiles.AssetVersion() + "/js/pages/join.js"} {
		if !strings.Contains(body, want) {
			return fmt.Errorf("join page lacks %s", want)
		}
	}
	return nil
}

func (w *world) joinPageListsSteps() error {
	body := w.web().page.Body.String()
	at := 0
	for i, step := range guide.Steps("") {
		marker := fmt.Sprintf(`<span class="guide-num" aria-hidden="true">%d</span>%s</h2>`, i+1, step.Title)
		next := strings.Index(body[at:], marker)
		if next < 0 {
			return fmt.Errorf("join page lacks step %d %q in order", i+1, step.Title)
		}
		at += next
	}
	return nil
}

func (w *world) defaultRequirementsServed() error {
	res := w.app.Do(http.MethodGet, "/api/am/requirements", "", nil)
	if res.Code != http.StatusOK {
		return fmt.Errorf("GET /api/am/requirements answered %d", res.Code)
	}
	var body api.RequirementsResponse
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		return err
	}
	var tools []string
	for _, hint := range body.Requirements {
		if len(hint.MacOS) == 0 || len(hint.Linux) == 0 {
			return fmt.Errorf("%s has no install steps for both systems", hint.Tool)
		}
		tools = append(tools, hint.Tool)
	}
	if strings.Join(tools, ",") != "git,go,node,corepack" {
		return fmt.Errorf("requirements list %v", tools)
	}
	return nil
}

func (w *world) getAnswers(path string, status int) error {
	if err := w.boot(); err != nil {
		return err
	}
	if res := w.app.Do(http.MethodGet, path, "", nil); res.Code != status {
		return fmt.Errorf("GET %s answered %d", path, res.Code)
	}
	return nil
}

func (w *world) seesFriendlyNotFound() error {
	page := w.web().page
	if page.Code != http.StatusNotFound {
		return fmt.Errorf("status %d", page.Code)
	}
	if !strings.Contains(page.Body.String(), "No session with that code") {
		return fmt.Errorf("not-found page lacks a friendly message")
	}
	return nil
}

var publicBoardFields = map[string]map[string]bool{
	"board_rows":  {"session": true, "display_name": true, "report_id": true, "tasks": true, "total": true, "cost_usd": true, "badges": true, "rank": true, "multitask": true, "live_cost_usd": true, "active_agents": true},
	"feed_events": {"session": true, "kind": true, "display_name": true, "task_id": true, "message": true},
}

var privateFieldName = regexp.MustCompile(`(?i)email|token|path|transcript|secret|device`)

func (w *world) boardFields(collection string) ([]string, error) {
	if err := w.boot(); err != nil {
		return nil, err
	}
	c, err := w.app.FindCollectionByNameOrId(collection)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, field := range c.Fields {
		if field.GetSystem() || field.GetHidden() || field.GetName() == "created" || field.GetName() == "updated" {
			continue
		}
		names = append(names, field.GetName())
	}
	return names, nil
}

func (w *world) boardCollectionsArePublicShaped() error {
	for collection, allowed := range publicBoardFields {
		names, err := w.boardFields(collection)
		if err != nil {
			return err
		}
		for _, name := range names {
			if !allowed[name] {
				return fmt.Errorf("%s has field %q outside the public board shape", collection, name)
			}
		}
	}
	return nil
}

func (w *world) boardCollectionsHoldNoPrivateFields() error {
	for collection := range publicBoardFields {
		names, err := w.boardFields(collection)
		if err != nil {
			return err
		}
		for _, name := range names {
			if privateFieldName.MatchString(name) {
				return fmt.Errorf("%s has private field %q", collection, name)
			}
		}
	}
	return nil
}

func (w *world) reportWithSlug(slug string) error {
	if err := w.boot(); err != nil {
		return err
	}
	c, err := w.app.FindCollectionByNameOrId("reports")
	if err != nil {
		return err
	}
	report := pbcore.NewRecord(c)
	report.Id = slug
	report.Set("status", "final")
	report.Set("doc", map[string]any{"participant": "Ada L.", "total": 82.7, "rank": 1, "of": 12, "session": map[string]any{"title": "Brno AI Engineering Workshop"}})
	if err := w.app.Save(report); err != nil {
		return err
	}
	w.web().report = report
	return nil
}

func (w *world) seesAdasReport() error {
	page := w.web().page
	if page.Code != http.StatusOK {
		return fmt.Errorf("status %d", page.Code)
	}
	if !strings.Contains(page.Body.String(), "Ada L. · Brno AI Engineering Workshop") {
		return fmt.Errorf("report page does not name Ada's report")
	}
	return nil
}

func (w *world) reportsNotListable() error {
	res := w.app.Do(http.MethodGet, "/api/collections/reports/records", "", nil)
	if res.Code == http.StatusForbidden {
		return nil
	}
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		return err
	}
	if len(list.Items) != 0 {
		return fmt.Errorf("anonymous reports list returned %d rows", len(list.Items))
	}
	return nil
}

func (w *world) reportDeleted() error {
	report := w.web().report
	report.Set("deleted", true)
	return w.app.Save(report)
}

func (w *world) reportURLShows(text string) error {
	if err := w.openPage("/r/" + w.web().report.Id); err != nil {
		return err
	}
	page := w.web().page
	if page.Code != http.StatusGone || !strings.Contains(page.Body.String(), text) {
		return fmt.Errorf("status %d, wanted 410 with %q", page.Code, text)
	}
	return nil
}

func (w *world) notFoundWithoutHint() error {
	first := w.web().page
	if first.Code != http.StatusNotFound {
		return fmt.Errorf("status %d", first.Code)
	}
	other := w.app.Do(http.MethodGet, "/r/zzzzzzzzzzzzzzz", "", map[string]string{"Accept": "text/html"})
	if other.Code != first.Code || other.Body.String() != first.Body.String() {
		return fmt.Errorf("not-found pages differ between slugs")
	}
	return nil
}

func (w *world) displayNameIs(name string) error {
	site := w.web()
	doc := map[string]any{}
	if err := site.report.UnmarshalJSONField("doc", &doc); err != nil {
		return err
	}
	doc["participant"] = name
	site.report.Set("doc", doc)
	return w.app.Save(site.report)
}

var unsafeDOMSink = regexp.MustCompile(`\.innerHTML\s*=|\.outerHTML\s*=|insertAdjacentHTML|document\.write\(`)

func (w *world) literalTextUnderCSP(policy string) error {
	if err := w.openPage("/r/" + w.web().report.Id); err != nil {
		return err
	}
	page := w.web().page
	if strings.Contains(page.Body.String(), "<img src=x") {
		return fmt.Errorf("report HTML contains the display name unescaped")
	}
	if got := page.Header().Get("Content-Security-Policy"); !strings.HasPrefix(got, policy) {
		return fmt.Errorf("CSP = %q", got)
	}
	return fs.WalkDir(webfiles.Static(), "js", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(name) != ".js" {
			return err
		}
		source, err := fs.ReadFile(webfiles.Static(), name)
		if err != nil {
			return err
		}
		if loc := unsafeDOMSink.FindIndex(source); loc != nil {
			return fmt.Errorf("%s writes HTML: %q", name, source[loc[0]:loc[1]])
		}
		return nil
	})
}

func (w *world) assetsEmbeddedWithinBudget() error {
	found, err := webfiles.ExternalReferences()
	if err != nil {
		return err
	}
	if len(found) > 0 {
		return fmt.Errorf("pages load from another origin: %v", found)
	}
	sizes, err := webfiles.PageScriptBytes()
	if err != nil {
		return err
	}
	for page, size := range sizes {
		if size > webfiles.ScriptBudgetBytes {
			return fmt.Errorf("%s ships %d bytes of JavaScript", page, size)
		}
	}
	if err := w.boot(); err != nil {
		return err
	}
	res := w.app.Do(http.MethodGet, "/static/js/pages/board.js", "", nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Header().Get("Content-Type"), "javascript") {
		return fmt.Errorf("embedded script: status %d type %q", res.Code, res.Header().Get("Content-Type"))
	}
	return nil
}

func newRecord(app pbcore.App, collection string, data map[string]any) (*pbcore.Record, error) {
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		return nil, err
	}
	record := pbcore.NewRecord(c)
	record.Load(data)
	return record, app.Save(record)
}

func (w *world) adminPageWith(target string, headers map[string]string) *httptest.ResponseRecorder {
	merged := map[string]string{"Accept": "text/html", "X-Forwarded-For": defaultIP}
	for key, value := range headers {
		merged[key] = value
	}
	return w.app.Do(http.MethodGet, target, "", merged)
}

func redirectsToLogin(target string, page *httptest.ResponseRecorder) error {
	if page.Code != http.StatusSeeOther || page.Header().Get("Location") != "/admin/login" {
		return fmt.Errorf("%s: status %d, Location %q, want 303 to /admin/login", target, page.Code, page.Header().Get("Location"))
	}
	return nil
}

func recordedRedirect(target string, recorded apiResult) error {
	if recorded.status != http.StatusSeeOther {
		return fmt.Errorf("%s: the recorded response is %d, want 303", target, recorded.status)
	}
	return nil
}

func (w *world) adminPageRedirectsSignedOut() error {
	if err := recordedRedirect("/admin", w.loop().response); err != nil {
		return err
	}
	return redirectsToLogin("/admin", w.adminPageWith("/admin", nil))
}

func (w *world) adminPageRedirectsWithCookie(target, cookie string) error {
	if err := recordedRedirect(target, w.loop().previous); err != nil {
		return err
	}
	return redirectsToLogin(target, w.adminPageWith(target, w.withCookie(cookie)))
}

func (w *world) landsOnSessionsPage() error {
	page := w.adminPageWith("/admin", w.withCookie(w.loop().adminCookie))
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "<title>Sessions · agentmark admin</title>") {
		return fmt.Errorf("signed-in /admin: status %d, want the sessions page", page.Code)
	}
	return nil
}
