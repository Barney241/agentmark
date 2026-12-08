package websession_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/websession"
)

const (
	publicURL   = "http://localhost:8090"
	clientIP    = "192.0.2.7"
	sessionCode = "TEST-WEB"
)

type world struct {
	app   *apptest.App
	a     apptest.Assignment
	token string
}

func newWorld(t *testing.T, env map[string]string) world {
	t.Helper()
	merged := map[string]string{"AGENTMARK_TRUSTED_PROXY_HEADERS": "X-Forwarded-For"}
	for key, value := range env {
		merged[key] = value
	}
	app := apptest.New(t, apptest.Config(t, merged))
	a := apptest.NewAssignment(t, app, "web")
	a.Session.Set("code", sessionCode)
	if err := app.Save(a.Session); err != nil {
		t.Fatal(err)
	}
	token, err := api.IssueDevice(app, a.Participant.Id, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	return world{app: app, a: a, token: token}
}

func freezeClock(t *testing.T, at time.Time) func(time.Duration) {
	t.Helper()
	restore := api.Clock
	current := at
	api.Clock = func() time.Time { return current }
	t.Cleanup(func() { api.Clock = restore })
	return func(step time.Duration) { current = current.Add(step) }
}

func (w world) open(t *testing.T, body string) websession.OpenResponse {
	t.Helper()
	rec := w.app.Do(http.MethodPost, websession.OpenPath, body, map[string]string{"Authorization": "Bearer " + w.token})
	if rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
	}
	var out websession.OpenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (w world) visit(target string, headers map[string]string) *httptest.ResponseRecorder {
	merged := map[string]string{"X-Forwarded-For": clientIP}
	for key, value := range headers {
		merged[key] = value
	}
	return w.app.Do(http.MethodGet, target, "", merged)
}

func signinPath(t *testing.T, link string) string {
	t.Helper()
	path := strings.TrimPrefix(link, publicURL)
	if !strings.HasPrefix(path, websession.SigninPagePrefix+websession.SigninCodePrefix) {
		t.Fatalf("sign-in link %q", link)
	}
	return path
}

func cookieFrom(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("no %s cookie in %v", name, rec.Header().Values("Set-Cookie"))
	return nil
}

func cookieHeader(cookie *http.Cookie) map[string]string {
	return map[string]string{"Cookie": cookie.Name + "=" + cookie.Value}
}

func (w world) signIn(t *testing.T) *http.Cookie {
	t.Helper()
	rec := w.visit(signinPath(t, w.open(t, "").SigninURL), nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/me" {
		t.Fatalf("redeem: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	return cookieFrom(t, rec, websession.CookieName)
}

func (w world) meStatus(cookie *http.Cookie) int {
	return w.visit(websession.MeDataPath, cookieHeader(cookie)).Code
}

func TestSigninLinkSignsInOnceWithSafeCookie(t *testing.T) {
	w := newWorld(t, nil)
	path := signinPath(t, w.open(t, "").SigninURL)
	rec := w.visit(path, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/me" {
		t.Fatalf("redeem: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q", got)
	}
	cookie := cookieFrom(t, rec, websession.CookieName)
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Secure {
		t.Errorf("cookie flags = %+v", cookie)
	}
	if !strings.HasPrefix(cookie.Value, websession.SessionTokenPrefix) || cookie.MaxAge != int(websession.SessionTTL/time.Second) {
		t.Errorf("cookie value/lifetime = %q %d", cookie.Value[:4], cookie.MaxAge)
	}
	if status := w.meStatus(cookie); status != http.StatusOK {
		t.Fatalf("me with cookie = %d", status)
	}
	reused := w.visit(path, nil)
	if reused.Code != http.StatusGone || !strings.Contains(reused.Body.String(), "agentmark open") {
		t.Fatalf("reused link = %d", reused.Code)
	}
	if got := reused.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy on refusal = %q", got)
	}
}

func TestSigninCookieIsSecureBehindHTTPS(t *testing.T) {
	w := newWorld(t, map[string]string{"AGENTMARK_PUBLIC_URL": "https://agentmark.example"})
	link := w.open(t, "").SigninURL
	rec := w.visit(strings.TrimPrefix(link, "https://agentmark.example"), nil)
	if cookie := cookieFrom(t, rec, websession.CookieName); !cookie.Secure {
		t.Fatalf("cookie not Secure behind https: %+v", cookie)
	}
}

func TestSigninLinkExpiresAfterTenMinutes(t *testing.T) {
	advance := freezeClock(t, time.Now().UTC())
	w := newWorld(t, nil)
	path := signinPath(t, w.open(t, "").SigninURL)
	advance(websession.SigninTTL + time.Second)
	if rec := w.visit(path, nil); rec.Code != http.StatusGone {
		t.Fatalf("expired link = %d", rec.Code)
	}
}

func TestUnknownSigninCodeIsRefused(t *testing.T) {
	w := newWorld(t, nil)
	rec := w.visit(websession.SigninPagePrefix+"ams_not-a-real-code-at-all", nil)
	if rec.Code != http.StatusGone || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("unknown code = %d cookies=%v", rec.Code, rec.Result().Cookies())
	}
}

func TestSigninRedemptionFailuresAreCappedPerIP(t *testing.T) {
	w := newWorld(t, nil)
	path := signinPath(t, w.open(t, "").SigninURL)
	for range websession.SigninFailureLimit {
		if err := api.RecordFailure(w.app, model.AuthFailureSignin, api.Hash("signin|"+clientIP)); err != nil {
			t.Fatal(err)
		}
	}
	if rec := w.visit(path, nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("capped redemption = %d", rec.Code)
	}
	if rec := w.app.Do(http.MethodGet, path, "", map[string]string{"X-Forwarded-For": "198.51.100.9"}); rec.Code != http.StatusSeeOther {
		t.Fatalf("other IP = %d", rec.Code)
	}
}

func TestEndedIdentityCannotSignInAndLosesItsWebSession(t *testing.T) {
	cases := map[string]func(w world) error{
		"device revoked": func(w world) error { return api.RevokeDevices(w.app, w.a.Participant.Id) },
		"participant deleted": func(w world) error {
			_, err := api.Tombstone(w.app, w.a.Participant.Id)
			return err
		},
	}
	for name, end := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, nil)
			cookie := w.signIn(t)
			pending := signinPath(t, w.open(t, "").SigninURL)
			if err := end(w); err != nil {
				t.Fatal(err)
			}
			if status := w.meStatus(cookie); status != http.StatusUnauthorized {
				t.Errorf("web session after %s = %d", name, status)
			}
			if rec := w.visit(pending, nil); rec.Code != http.StatusGone {
				t.Errorf("sign-in after %s = %d", name, rec.Code)
			}
		})
	}
}

func TestWebSessionEndsAfterThirtyDays(t *testing.T) {
	advance := freezeClock(t, time.Now().UTC())
	w := newWorld(t, nil)
	cookie := w.signIn(t)
	advance(websession.SessionTTL + time.Minute)
	if status := w.meStatus(cookie); status != http.StatusUnauthorized {
		t.Fatalf("me after 30 days = %d", status)
	}
}

func TestSignOutNeedsSameOriginAndEndsTheSession(t *testing.T) {
	w := newWorld(t, nil)
	cookie := w.signIn(t)
	forged := w.app.Do(http.MethodPost, websession.SignoutPath, "", map[string]string{"Cookie": cookie.Name + "=" + cookie.Value, "Origin": "https://evil.example"})
	if forged.Code != http.StatusForbidden {
		t.Fatalf("cross-site sign-out = %d", forged.Code)
	}
	if status := w.meStatus(cookie); status != http.StatusOK {
		t.Fatalf("cross-site sign-out ended the session: %d", status)
	}
	rec := w.app.Do(http.MethodPost, websession.SignoutPath, "", map[string]string{"Cookie": cookie.Name + "=" + cookie.Value, "Origin": publicURL})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("sign-out = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if cleared := cookieFrom(t, rec, websession.CookieName); cleared.MaxAge >= 0 || cleared.Value != "" {
		t.Errorf("cookie not cleared: %+v", cleared)
	}
	if status := w.meStatus(cookie); status != http.StatusUnauthorized {
		t.Fatalf("me after sign-out = %d", status)
	}
}

func TestMeShowsOnlyTheSignedInParticipant(t *testing.T) {
	w := newWorld(t, nil)
	other := apptest.NewAssignment(t, w.app, "other")
	cookie := w.signIn(t)
	rec := w.visit(websession.MeDataPath, cookieHeader(cookie))
	var view websession.MeView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Name != "Ada" || view.Run == nil || len(view.Tasks) != 1 || view.Tasks[0].TaskID != "web" {
		t.Fatalf("me = %+v", view)
	}
	if view.Tasks[0].Folder != "agentmark-"+sessionCode+"/1-web" || view.Tasks[0].Status != "assigned" {
		t.Errorf("task = %+v", view.Tasks[0])
	}
	own := w.visit("/api/am/web/tasks/"+w.a.AssignmentTask.Id+"/brief", cookieHeader(cookie))
	if own.Code != http.StatusOK {
		t.Fatalf("own brief = %d", own.Code)
	}
	if strings.Contains(own.Body.String(), "amt_") {
		t.Errorf("brief leaks a task token: %s", own.Body.String())
	}
	foreign := w.visit("/api/am/web/tasks/"+other.AssignmentTask.Id+"/brief", cookieHeader(cookie))
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("someone else's brief = %d", foreign.Code)
	}
	if rec := w.visit(websession.MeDataPath, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("me without cookie = %d", rec.Code)
	}
}

func TestMePageSignedOutAsksToRunOpen(t *testing.T) {
	w := newWorld(t, nil)
	rec := w.visit(websession.MePagePath, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "agentmark open") || strings.Contains(rec.Body.String(), "data-viewer") {
		t.Fatalf("signed-out /me = %d", rec.Code)
	}
}

func TestPublicPagesShowTheViewerOnlyWithACookie(t *testing.T) {
	w := newWorld(t, nil)
	cookie := w.signIn(t)
	for _, path := range []string{"/", "/s/" + w.a.Session.GetString("code"), "/me"} {
		anonymous := w.visit(path, nil).Body.String()
		if strings.Contains(anonymous, "Signed in as") || strings.Contains(anonymous, "Continue to your session") {
			t.Errorf("%s without cookie shows a viewer", path)
		}
		signed := w.visit(path, cookieHeader(cookie)).Body.String()
		if !strings.Contains(signed, "Signed in as <strong data-viewer-name>Ada</strong>") || !strings.Contains(signed, `action="/signout"`) {
			t.Errorf("%s with cookie lacks the viewer bar", path)
		}
	}
	if landing := w.visit("/", cookieHeader(cookie)).Body.String(); !strings.Contains(landing, "Continue to your session") {
		t.Errorf("landing lacks the continue card")
	}
	board := w.visit("/s/"+w.a.Session.GetString("code"), cookieHeader(cookie)).Body.String()
	if !strings.Contains(board, `name="am:viewer-name" content="Ada"`) {
		t.Errorf("board lacks the viewer name meta")
	}
}

func TestPairingSignsInTheBrowserThatAskedForIt(t *testing.T) {
	w := newWorld(t, nil)
	if rec := w.app.Do(http.MethodPost, websession.PairingPath, "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("pairing without Origin = %d", rec.Code)
	}
	created := w.app.Do(http.MethodPost, websession.PairingPath, "", map[string]string{"Origin": publicURL})
	if created.Code != http.StatusOK {
		t.Fatalf("pairing = %d %s", created.Code, created.Body.String())
	}
	var pairing websession.PairingCode
	if err := json.Unmarshal(created.Body.Bytes(), &pairing); err != nil {
		t.Fatal(err)
	}
	browser := cookieFrom(t, created, websession.PairCookieName)
	if !browser.HttpOnly || browser.SameSite != http.SameSiteStrictMode || browser.Path != websession.PairingPath {
		t.Errorf("pair cookie flags = %+v", browser)
	}
	if !strings.HasPrefix(pairing.PairCode, websession.PairCodePrefix) || len(pairing.PairCode) < len(websession.PairCodePrefix)+26 {
		t.Fatalf("pair code %q", pairing.PairCode[:4])
	}
	if got := pairingStatus(t, w, cookieHeader(browser)); got.Status != websession.PairingWaiting {
		t.Fatalf("before join = %+v", got)
	}
	if out := w.open(t, `{"pair":"`+pairing.PairCode+`"}`); !out.Paired {
		t.Fatalf("bind refused")
	}
	if out := w.open(t, `{"pair":"`+pairing.PairCode+`"}`); out.Paired {
		t.Fatalf("pairing bound twice")
	}
	if got := pairingStatus(t, w, nil); got.Status != websession.PairingExpired {
		t.Fatalf("another browser sees %+v", got)
	}
	rec := w.visit(websession.PairingPath, cookieHeader(browser))
	var state websession.PairingState
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if state.Status != websession.PairingSignedIn || state.Name != "Ada" {
		t.Fatalf("after join = %+v", state)
	}
	session := cookieFrom(t, rec, websession.CookieName)
	if status := w.meStatus(session); status != http.StatusOK {
		t.Fatalf("paired browser me = %d", status)
	}
	if again := pairingStatus(t, w, cookieHeader(browser)); again.Status != websession.PairingExpired {
		t.Fatalf("pairing consumed twice: %+v", again)
	}
	if signedIn := pairingStatus(t, w, bothCookies(browser, session)); signedIn.Status != websession.PairingSignedIn {
		t.Fatalf("signed-in browser sees %+v", signedIn)
	}
}

func TestPairingExpiresAndIsReplacedForTheSameBrowser(t *testing.T) {
	advance := freezeClock(t, time.Now().UTC())
	w := newWorld(t, nil)
	created := w.app.Do(http.MethodPost, websession.PairingPath, "", map[string]string{"Origin": publicURL})
	browser := cookieFrom(t, created, websession.PairCookieName)
	var first websession.PairingCode
	if err := json.Unmarshal(created.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	advance(websession.PairingTTL + time.Second)
	if got := pairingStatus(t, w, cookieHeader(browser)); got.Status != websession.PairingExpired {
		t.Fatalf("after TTL = %+v", got)
	}
	if out := w.open(t, `{"pair":"`+first.PairCode+`"}`); out.Paired {
		t.Fatalf("expired pairing bound")
	}
	renewed := w.app.Do(http.MethodPost, websession.PairingPath, "", map[string]string{"Origin": publicURL, "Cookie": browser.Name + "=" + browser.Value})
	var second websession.PairingCode
	if err := json.Unmarshal(renewed.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if second.PairCode == first.PairCode {
		t.Fatalf("expired pair code reused")
	}
	if got := pairingStatus(t, w, cookieHeader(browser)); got.Status != websession.PairingWaiting {
		t.Fatalf("renewed pairing = %+v", got)
	}
}

func TestJoinWithPairCodeBindsThePairing(t *testing.T) {
	w := newWorld(t, nil)
	apptest.Save(t, w.app, "sessions", map[string]any{"code": "PAIR-JN01", "title": "Pairing", "status": "open", "n_tasks": 1, "time_box_min": 30})
	created := w.app.Do(http.MethodPost, websession.PairingPath, "", map[string]string{"Origin": publicURL})
	browser := cookieFrom(t, created, websession.PairCookieName)
	var pairing websession.PairingCode
	if err := json.Unmarshal(created.Body.Bytes(), &pairing); err != nil {
		t.Fatal(err)
	}
	body := `{"code":"PAIR-JN01","name":"Grace","device_name":"laptop","pair":"` + pairing.PairCode + `"}`
	joined := w.app.Do(http.MethodPost, "/api/am/join", body, map[string]string{"X-Forwarded-For": clientIP})
	if joined.Code != http.StatusOK || !strings.Contains(joined.Body.String(), `"paired":true`) {
		t.Fatalf("join = %d %s", joined.Code, joined.Body.String())
	}
	if got := pairingStatus(t, w, cookieHeader(browser)); got.Status != websession.PairingSignedIn || got.Name != "Grace" {
		t.Fatalf("after join = %+v", got)
	}
}

func pairingStatus(t *testing.T, w world, headers map[string]string) websession.PairingState {
	t.Helper()
	rec := w.visit(websession.PairingPath, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("pairing status = %d", rec.Code)
	}
	var state websession.PairingState
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	return state
}

const firefoxOnLinux = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"

func (w world) newPairing(t *testing.T, headers map[string]string) (websession.PairingCode, *http.Cookie) {
	t.Helper()
	merged := map[string]string{"Origin": publicURL, "User-Agent": firefoxOnLinux}
	for key, value := range headers {
		merged[key] = value
	}
	rec := w.app.Do(http.MethodPost, websession.PairingPath, "", merged)
	if rec.Code != http.StatusOK {
		t.Fatalf("pairing = %d %s", rec.Code, rec.Body.String())
	}
	var code websession.PairingCode
	if err := json.Unmarshal(rec.Body.Bytes(), &code); err != nil {
		t.Fatal(err)
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == websession.PairCookieName {
			return code, cookie
		}
	}
	return code, nil
}

func bothCookies(browser, session *http.Cookie) map[string]string {
	return map[string]string{"Cookie": browser.Name + "=" + browser.Value + "; " + session.Name + "=" + session.Value}
}

func TestPairingTellsTheTerminalWhichBrowserItSignsIn(t *testing.T) {
	w := newWorld(t, nil)
	pairing, _ := w.newPairing(t, nil)
	out := w.open(t, `{"pair":"`+pairing.PairCode+`"}`)
	if !out.Paired || out.PairedBrowser == nil || out.PairedBrowser.Browser != "Firefox on Linux" || out.PairedBrowser.OpenedAt.IsZero() {
		t.Fatalf("paired browser = %+v", out.PairedBrowser)
	}
	if out.SigninURL != "" {
		t.Errorf("pairing also minted a sign-in link")
	}
}

func TestSecondTabKeepsTheFirstTabsCodeValid(t *testing.T) {
	w := newWorld(t, nil)
	first, browser := w.newPairing(t, nil)
	second, again := w.newPairing(t, cookieHeader(browser))
	if again != nil {
		t.Fatalf("second tab replaced the browser cookie")
	}
	if first.PairCode == second.PairCode {
		t.Fatalf("both tabs share one code")
	}
	if out := w.open(t, `{"pair":"`+first.PairCode+`"}`); !out.Paired {
		t.Fatalf("first tab's code stopped working after a second tab opened")
	}
	if out := w.open(t, `{"pair":"`+second.PairCode+`"}`); out.Paired {
		t.Fatalf("the same browser was bound twice")
	}
	firstTab := w.visit(websession.PairingPath, cookieHeader(browser))
	session := cookieFrom(t, firstTab, websession.CookieName)
	if got := pairingStatus(t, w, bothCookies(browser, session)); got.Status != websession.PairingSignedIn {
		t.Fatalf("second tab after the first signed in = %+v", got)
	}
}

func TestReloadAfterBindStillSignsIn(t *testing.T) {
	w := newWorld(t, nil)
	pairing, browser := w.newPairing(t, nil)
	if out := w.open(t, `{"pair":"`+pairing.PairCode+`"}`); !out.Paired {
		t.Fatal("bind refused")
	}
	if got := pairingStatus(t, w, cookieHeader(browser)); got.Status != websession.PairingSignedIn {
		t.Fatalf("reloaded page after bind = %+v", got)
	}
}

func TestBoundPairingMustBeRedeemedSoon(t *testing.T) {
	advance := freezeClock(t, time.Now().UTC())
	w := newWorld(t, nil)
	pairing, browser := w.newPairing(t, nil)
	if out := w.open(t, `{"pair":"`+pairing.PairCode+`"}`); !out.Paired {
		t.Fatal("bind refused")
	}
	advance(websession.PairingRedeemWindow + time.Second)
	if got := pairingStatus(t, w, cookieHeader(browser)); got.Status != websession.PairingExpired {
		t.Fatalf("stale bound pairing = %+v", got)
	}
}

func TestOnlyOneConcurrentBindWins(t *testing.T) {
	w := newWorld(t, nil)
	first, browser := w.newPairing(t, nil)
	second, _ := w.newPairing(t, cookieHeader(browser))
	other := apptest.NewAssignment(t, w.app, "rival")
	rivalToken, err := api.IssueDevice(w.app, other.Participant.Id, "rival-laptop")
	if err != nil {
		t.Fatal(err)
	}
	rivalDevice, err := w.app.FindFirstRecordByFilter("devices", "token_hash = {:h}", map[string]any{"h": api.Hash(rivalToken)})
	if err != nil {
		t.Fatal(err)
	}
	ownDevice, err := w.app.FindFirstRecordByFilter("devices", "token_hash = {:h}", map[string]any{"h": api.Hash(w.token)})
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan bool, 2)
	var wg sync.WaitGroup
	for _, bind := range []struct{ code, participant, device string }{
		{first.PairCode, w.a.Participant.Id, ownDevice.Id},
		{second.PairCode, other.Participant.Id, rivalDevice.Id},
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			browser, err := websession.Bind(w.app, bind.code, bind.participant, bind.device)
			if err != nil {
				t.Error(err)
			}
			results <- browser != nil
		}()
	}
	wg.Wait()
	close(results)
	won := 0
	for paired := range results {
		if paired {
			won++
		}
	}
	if won != 1 {
		t.Fatalf("%d binds won, want exactly 1", won)
	}
}

func TestSignoutAllEndsEveryWebSession(t *testing.T) {
	w := newWorld(t, nil)
	laptop, phone := w.signIn(t), w.signIn(t)
	rec := w.app.Do(http.MethodPost, websession.OpenPath, `{"signout":"all"}`, map[string]string{"Authorization": "Bearer " + w.token})
	var out websession.OpenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("signout all = %d %s", rec.Code, rec.Body.String())
	}
	if out.SignedOut == nil || *out.SignedOut != 2 {
		t.Fatalf("signed out = %v", out.SignedOut)
	}
	for _, cookie := range []*http.Cookie{laptop, phone} {
		if status := w.meStatus(cookie); status != http.StatusUnauthorized {
			t.Errorf("web session after signout --all = %d", status)
		}
	}
	if anonymous := w.app.Do(http.MethodPost, websession.OpenPath, `{"signout":"all"}`, nil); anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("signout without a device token = %d", anonymous.Code)
	}
}

func webRows(t *testing.T, w world, participantID string) int {
	t.Helper()
	total := 0
	for _, collection := range []string{"web_sessions", "web_signins", "web_pairings"} {
		n, err := w.app.CountRecords(collection, dbx.HashExp{"participant": participantID})
		if err != nil {
			t.Fatal(err)
		}
		total += int(n)
	}
	return total
}

func TestDeleteAndRevokeRemoveWebRows(t *testing.T) {
	cases := map[string]func(w world) error{
		"device revoked": func(w world) error { return api.RevokeDevices(w.app, w.a.Participant.Id) },
		"participant deleted": func(w world) error {
			_, err := api.Tombstone(w.app, w.a.Participant.Id)
			return err
		},
	}
	for name, end := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, nil)
			w.signIn(t)
			w.open(t, "")
			pairing, _ := w.newPairing(t, nil)
			w.open(t, `{"pair":"`+pairing.PairCode+`"}`)
			if webRows(t, w, w.a.Participant.Id) < 3 {
				t.Fatalf("setup made too few web rows")
			}
			if err := end(w); err != nil {
				t.Fatal(err)
			}
			if left := webRows(t, w, w.a.Participant.Id); left != 0 {
				t.Fatalf("%d web rows left after %s", left, name)
			}
		})
	}
}

func TestSweepRemovesStaleWebRows(t *testing.T) {
	start := time.Now().UTC()
	advance := freezeClock(t, start)
	w := newWorld(t, nil)
	w.signIn(t)
	w.open(t, "")
	w.newPairing(t, nil)
	advance(websession.SessionTTL + time.Hour)
	fresh := w.signIn(t)
	if err := websession.Sweep(w.app, start.Add(websession.SessionTTL+time.Hour)); err != nil {
		t.Fatal(err)
	}
	for collection, want := range map[string]int64{"web_sessions": 1, "web_signins": 0, "web_pairings": 0, "web_pair_codes": 0} {
		n, err := w.app.CountRecords(collection)
		if err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("%s has %d rows after the sweep, want %d", collection, n, want)
		}
	}
	if status := w.meStatus(fresh); status != http.StatusOK {
		t.Fatalf("the sweep ended a live session: %d", status)
	}
}

func TestSweepForgetsWebRowsOnceRetentionPasses(t *testing.T) {
	w := newWorld(t, nil)
	w.signIn(t)
	closedAt := time.Now().UTC().AddDate(0, 0, -3)
	w.a.Session.Set("status", "closed")
	w.a.Session.Set("closes_at", closedAt)
	w.a.Session.Set("retention_days", 1)
	if err := w.app.Save(w.a.Session); err != nil {
		t.Fatal(err)
	}
	if err := websession.Sweep(w.app, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if left := webRows(t, w, w.a.Participant.Id); left != 0 {
		t.Fatalf("%d web rows left after retention", left)
	}
}
