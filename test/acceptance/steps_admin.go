package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/admin"
	"github.com/Barney241/agentmark/internal/api"
	amcore "github.com/Barney241/agentmark/internal/core"
	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	envSecret      = "env-secret-that-is-long-enough"
	proxyClientIP  = "203.0.113.77"
	directClientIP = "192.0.2.1"
	pagesOwner     = "T6 serves the admin pages"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type adminWorld struct {
	logs     *syncBuffer
	sleeps   []time.Duration
	attempts []apiResult
	loggedIn bool
}

func (w *world) adminState() *adminWorld {
	l := w.loop()
	if l.admin == nil {
		l.admin = &adminWorld{logs: &syncBuffer{}}
		restore := logx.SetOutput(l.admin.logs)
		w.cleanups = append(w.cleanups, restore)
	}
	return l.admin
}

func (w *world) registerAdmin(sc *godog.ScenarioContext) {
	sc.Step(`^AGENTMARK_ADMIN_SECRET_FILE points at a file containing "([^"]*)"$`, w.adminSecretFile)
	sc.Step(`^I open "/admin"$`, w.openAdminPage)
	sc.Step(`^I am redirected to "/admin/login"$`, w.adminPageRedirectsSignedOut)
	sc.Step(`^I submit secret "([^"]*)" and name "([^"]*)"$`, w.submitSecretAs)
	sc.Step(`^I submit secret "([^"]*)"$`, w.submitSecret)
	sc.Step(`^I get cookie "am_admin" with HttpOnly, Secure, SameSite=Strict and Max-Age (\d+)$`, w.adminCookieAttributes)
	sc.Step(`^I land on the sessions page$`, w.landsOnSessionsPage)
	sc.Step(`^the audit log has "([^"]*)" by "([^"]*)"$`, w.auditBy)
	sc.Step(`^I get 401 "bad_secret", and no cookie; the check is a constant-time compare of SHA-256 digests$`, w.badSecretNoCookie)
	sc.Step(`^the audit log has "login.failed" with my IP hash and never the submitted value$`, w.failedLoginAudited)
	sc.Step(`^neither AGENTMARK_ADMIN_SECRET nor AGENTMARK_ADMIN_SECRET_FILE is set$`, w.noAdminSecret)
	sc.Step(`^I open "/admin" or call any "/api/am/admin/\*" route$`, w.callAdminSurfaces)
	sc.Step(`^I get 404 "admin_disabled"$`, w.allAdminDisabled)
	sc.Step(`^the server log says "([^"]*)"$`, w.serverLogSays)
	sc.Step(`^AGENTMARK_ADMIN_SECRET is "([^"]*)"$`, w.shortAdminSecret)
	sc.Step(`^agentmarkd logs an error and the admin view stays disabled$`, w.shortSecretDisabled)
	sc.Step(`^both AGENTMARK_ADMIN_SECRET and AGENTMARK_ADMIN_SECRET_FILE are set$`, w.bothSecretsSet)
	sc.Step(`^only the file's secret logs in$`, w.onlyFileSecretWorks)
	sc.Step(`^I logged in 12 hours and 1 minute ago$`, w.loggedInLongAgo)
	sc.Step(`^I load "([^"]*)"$`, w.loadAdminPage)
	sc.Step(`^I am redirected to "/admin/login" and the API returns 401 "admin_login_required"$`, w.expiredCookieRefused)
	sc.Step(`^I send a cookie "am_admin" that is not in admin_sessions, or was logged out$`, w.forgedAndRevokedCookies)
	sc.Step(`^I get 401 "admin_login_required"$`, w.allLoginRequired)
	sc.Step(`^one IP submits (\d+) wrong secrets within 15 minutes$`, w.bruteForce)
	sc.Step(`^attempts 6, 7 and 8 are answered after a delay of 2, 4 and 8 seconds, growing to at most 60 s$`, w.growingDelay)
	sc.Step(`^more than 10 attempts per minute from that IP get 429 "rate_limited" from the PocketBase limiter$`, w.pocketBaseLimits)
	sc.Step(`^each attempt is audit-logged$`, w.eachAttemptAudited)
	sc.Step(`^participants on the venue NAT IP sent (\d+) wrong secrets$`, w.natFailures)
	sc.Step(`^I log in from another IP with the right secret$`, w.loginFromOtherIP)
	sc.Step(`^I get the cookie without any delay, because there is no global lock$`, w.cookieWithoutDelay)
	sc.Step(`^AGENTMARK_TRUSTED_PROXY_HEADERS is "X-Forwarded-For"$`, w.trustedProxyHeader)
	sc.Step(`^failures are counted per forwarded client IP, not per proxy IP$`, w.failuresPerForwardedIP)
	sc.Step(`^it is unset$`, w.trustedProxyUnset)
	sc.Step(`^the proxy IP is used and a startup warning says rate limits see one client$`, w.proxyIPUsed)
	sc.Step(`^I request "(/admin/login\?secret=[^"]*)"$`, w.secretInURL)
	sc.Step(`^it is not accepted as a login and the query string is not logged$`, w.urlSecretRefused)
	sc.Step(`^a valid admin cookie$`, w.validAdminCookie)
	sc.Step(`^a POST to "([^"]*)" arrives with Origin "([^"]*)"$`, w.crossSitePost)
	sc.Step(`^it gets 403 "bad_origin"$`, w.badOrigin)
	sc.Step(`^I click logout$`, w.clickLogout)
	sc.Step(`^the admin session row is revoked \(kept so audit rows keep their admin_session link\), the cookie is cleared, and the old cookie value no longer works$`, w.logoutClears)
	sc.Step(`^I create a session with join code auto-generated, n_tasks 3, time box 75, seed, tier mix, tag filter or track choice, and interrupts$`, w.adminCreatesFullSession)
	sc.Step(`^it appears in the list as "draft"$`, w.sessionListedDraft)
	sc.Step(`^I can open, stop \(pause joins and starts\) and close it$`, w.sessionLifecycle)
	sc.Step(`^each action is audit-logged with before and after values$`, w.lifecycleAudited)
	sc.Step(`^I paste "([^"]*)"$`, w.pasteRoster)
	sc.Step(`^1 row is added and line 3 is rejected with "missing email"$`, w.rosterImportResult)
	sc.Step(`^the roster lists claimed state, devices and last seen$`, w.rosterListing)
	sc.Step(`^I revoke Ada's device$`, w.revokeAdaDevice)
	sc.Step(`^her CLI gets "device revoked" and the audit log records it$`, w.revokedCLI)
	sc.Step(`^session "([^"]*)" is running$`, w.sessionRunning)
	sc.Step(`^I see each participant with claimed/started state, per-task status, live spend, active agents, last activity and flags$`, w.monitorRows)
	sc.Step(`^it refreshes every 5 seconds without reload$`, pendingUntil(pagesOwner))
	sc.Step(`^I set retention to (\d+) days for a session$`, w.setRetention)
	sc.Step(`^the purge date updates$`, w.purgeDateUpdated)
	sc.Step(`^I delete Ada's data and type her display name to confirm$`, w.adminDeletesAda)
	sc.Step(`^her data is purged as in "Delete my data" and the audit log keeps only "participant.delete" with her participant id$`, w.adminDeleteAudited)
	sc.Step(`^I can filter the audit log by action and target and every row shows actor, action, target, time and reason$`, w.auditFilter)
	sc.Step(`^no API route can edit or delete audit rows$`, w.auditImmutable)
}

func (w *world) adminSecretFile(secret string) error {
	l := w.loop()
	w.adminState()
	path := filepath.Join(w.root, "admin_secret")
	if err := os.WriteFile(path, []byte(secret+"\n"), 0o600); err != nil {
		return err
	}
	delete(w.env, "AGENTMARK_ADMIN_SECRET")
	w.env["AGENTMARK_ADMIN_SECRET_FILE"] = path
	l.adminSecret = secret
	return nil
}

func (w *world) rawAdmin(method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	merged := map[string]string{"Content-Type": "application/json", "X-Forwarded-For": defaultIP}
	for key, value := range headers {
		merged[key] = value
	}
	rec := w.app.Do(method, target, body, merged)
	l := w.loop()
	l.previous, l.response = l.response, responseOf(rec)
	return rec
}

func (w *world) openAdminPage() error {
	if err := w.serve(); err != nil {
		return err
	}
	w.rawAdmin(http.MethodGet, "/admin", "", nil)
	return nil
}

func (w *world) attemptLogin(secret, name, ip string) error {
	if err := w.serve(); err != nil {
		return err
	}
	l := w.loop()
	l.adminCookie, l.notes["set-cookie"] = "", ""
	if err := w.adminLogin(secret, name, ip); err != nil {
		return err
	}
	w.adminState().attempts = append(w.adminState().attempts, l.response)
	return nil
}

func (w *world) submitSecretAs(secret, name string) error {
	return w.attemptLogin(secret, name, successIP)
}

func (w *world) submitSecret(secret string) error { return w.attemptLogin(secret, "", successIP) }

func (w *world) adminCookieAttributes(maxAge int) error {
	header := w.loop().notes["set-cookie"]
	for _, want := range []string{"am_admin=", "HttpOnly", "Secure", "SameSite=Strict", fmt.Sprintf("Max-Age=%d", maxAge)} {
		if !strings.Contains(header, want) {
			return fmt.Errorf("Set-Cookie %q lacks %s", header, want)
		}
	}
	return nil
}

func (w *world) auditBy(action, actor string) error {
	record, err := w.app.FindFirstRecordByFilter("audit_log", "action = {:a} && actor = {:actor}", dbx.Params{"a": action, "actor": actor})
	if err != nil || record == nil {
		return fmt.Errorf("no %q by %q in the audit log", action, actor)
	}
	return nil
}

func (w *world) badSecretNoCookie() error {
	l := w.loop()
	if l.response.status != http.StatusUnauthorized || l.response.field("error") != admin.ErrBadSecret {
		return fmt.Errorf("login: %d %s", l.response.status, l.response.body)
	}
	if l.adminCookie != "" {
		return fmt.Errorf("a cookie was set")
	}
	return nil
}

func (w *world) failedLoginAudited() error {
	record, err := w.auditHas(admin.ActionLoginFailed)
	if err != nil {
		return err
	}
	if record.GetString("ip_hash") != api.Hash("ip|"+successIP) {
		return fmt.Errorf("ip_hash %q", record.GetString("ip_hash"))
	}
	raw, _ := json.Marshal(record.FieldsData())
	if strings.Contains(string(raw), "wrong") {
		return fmt.Errorf("audit row holds the submitted secret: %s", raw)
	}
	return nil
}

func (w *world) noAdminSecret() error {
	w.adminState()
	delete(w.env, "AGENTMARK_ADMIN_SECRET")
	delete(w.env, "AGENTMARK_ADMIN_SECRET_FILE")
	return nil
}

func (w *world) callAdminSurfaces() error {
	if err := w.serve(); err != nil {
		return err
	}
	var failures []string
	for _, call := range [][2]string{
		{http.MethodGet, "/admin"}, {http.MethodGet, "/admin/login"}, {http.MethodGet, "/api/am/admin/sessions"},
		{http.MethodPost, admin.LoginPath}, {http.MethodGet, "/api/am/admin/audit"}, {http.MethodPost, "/api/am/admin/tasks/sync"},
	} {
		res := responseOf(w.rawAdmin(call[0], call[1], `{"secret":"x"}`, map[string]string{"Origin": loopPublicURL}))
		if res.status != http.StatusNotFound || res.field("error") != admin.ErrAdminDisabled {
			failures = append(failures, fmt.Sprintf("%s %s: %d %s", call[0], call[1], res.status, res.body))
		}
	}
	w.loop().notes["disabled-failures"] = strings.Join(failures, "; ")
	return nil
}

func (w *world) allAdminDisabled() error {
	if failures := w.loop().notes["disabled-failures"]; failures != "" {
		return fmt.Errorf("not disabled: %s", failures)
	}
	return nil
}

func (w *world) serverLogSays(line string) error {
	if logs := w.adminState().logs.String(); !strings.Contains(logs, line) {
		return fmt.Errorf("log lacks %q:\n%s", line, logs)
	}
	return nil
}

func (w *world) shortAdminSecret(secret string) error {
	w.adminState()
	delete(w.env, "AGENTMARK_ADMIN_SECRET_FILE")
	w.env["AGENTMARK_ADMIN_SECRET"] = secret
	return nil
}

func (w *world) shortSecretDisabled() error {
	if err := w.serve(); err != nil {
		return err
	}
	logs := w.adminState().logs.String()
	if !strings.Contains(logs, "level=ERROR") || !strings.Contains(logs, amcore.AdminDisabledPrefix) {
		return fmt.Errorf("no error logged:\n%s", logs)
	}
	res := responseOf(w.rawAdmin(http.MethodPost, admin.LoginPath, `{"secret":"admin"}`, nil))
	if res.status != http.StatusNotFound || res.field("error") != admin.ErrAdminDisabled {
		return fmt.Errorf("login with the short secret: %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) bothSecretsSet() error {
	w.env["AGENTMARK_ADMIN_SECRET"] = envSecret
	return nil
}

func (w *world) onlyFileSecretWorks() error {
	if err := w.attemptLogin(envSecret, "Organizer", successIP); err != nil {
		return err
	}
	if w.loop().adminCookie != "" {
		return fmt.Errorf("the env secret logged in")
	}
	if err := w.attemptLogin(w.loop().adminSecret, "Organizer", successIP); err != nil {
		return err
	}
	if w.loop().adminCookie == "" {
		return fmt.Errorf("the file secret did not log in: %d %s", w.loop().response.status, w.loop().response.body)
	}
	return nil
}

func (w *world) currentAdminSession() (*core.Record, error) {
	return w.app.FindFirstRecordByFilter("admin_sessions", "token_hash = {:h}", dbx.Params{"h": api.Hash(w.loop().adminCookie)})
}

func (w *world) loggedInLongAgo() error {
	if err := w.attemptLogin(w.loop().adminSecret, "Organizer", successIP); err != nil {
		return err
	}
	session, err := w.currentAdminSession()
	if err != nil {
		return err
	}
	loggedIn := time.Now().UTC().Add(-(12*time.Hour + time.Minute))
	session.Set("expires", loggedIn.Add(admin.SessionTTL))
	return w.app.Save(session)
}

func (w *world) withCookie(cookie string) map[string]string {
	return map[string]string{"Cookie": admin.CookieName + "=" + cookie, "Origin": loopPublicURL}
}

func (w *world) loadAdminPage(page string) error {
	cookie := w.loop().adminCookie
	w.rawAdmin(http.MethodGet, page, "", w.withCookie(cookie))
	w.rawAdmin(http.MethodGet, "/api/am/admin/sessions", "", w.withCookie(cookie))
	return nil
}

func (w *world) expiredCookieRefused() error {
	res := w.loop().response
	if res.status != http.StatusUnauthorized || res.field("error") != admin.ErrLoginRequired {
		return fmt.Errorf("API with an expired cookie: %d %s", res.status, res.body)
	}
	return w.adminPageRedirectsWithCookie("/admin/s/abc/monitor", w.loop().adminCookie)
}

func (w *world) forgedAndRevokedCookies() error {
	if err := w.attemptLogin(w.loop().adminSecret, "Organizer", successIP); err != nil {
		return err
	}
	old := w.loop().adminCookie
	if res := responseOf(w.rawAdmin(http.MethodPost, admin.LogoutPath, "", w.withCookie(old))); res.status != http.StatusNoContent {
		return fmt.Errorf("logout: %d %s", res.status, res.body)
	}
	var failures []string
	for _, cookie := range []string{"forged-cookie-value", old} {
		res := responseOf(w.rawAdmin(http.MethodGet, "/api/am/admin/sessions", "", w.withCookie(cookie)))
		if res.status != http.StatusUnauthorized || res.field("error") != admin.ErrLoginRequired {
			failures = append(failures, fmt.Sprintf("%d %s", res.status, res.body))
		}
	}
	w.loop().notes["cookie-failures"] = strings.Join(failures, "; ")
	return nil
}

func (w *world) allLoginRequired() error {
	if failures := w.loop().notes["cookie-failures"]; failures != "" {
		return fmt.Errorf("accepted: %s", failures)
	}
	return nil
}

func (w *world) recordSleeps() *adminWorld {
	state := w.adminState()
	admin.Sleep.Use(func(_ context.Context, d time.Duration) { state.sleeps = append(state.sleeps, d) })
	return state
}

func (w *world) bruteForce(count int) error {
	if err := w.serve(); err != nil {
		return err
	}
	state := w.recordSleeps()
	for range count {
		if err := w.attemptLogin("wrong-secret", "", bruteForceIP); err != nil {
			return err
		}
	}
	if len(state.attempts) != count {
		return fmt.Errorf("%d attempts", len(state.attempts))
	}
	return nil
}

func (w *world) growingDelay() error {
	state := w.adminState()
	want := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second}
	if fmt.Sprint(state.sleeps) != fmt.Sprint(want) {
		return fmt.Errorf("delays %v, want %v", state.sleeps, want)
	}
	if got := admin.FailureDelay(40); got != admin.MaxDelay || admin.MaxDelay != 60*time.Second {
		return fmt.Errorf("delay after many failures %s", got)
	}
	return nil
}

func (w *world) pocketBaseLimits() error {
	state := w.adminState()
	for range 4 {
		if err := w.attemptLogin("wrong-secret", "", bruteForceIP); err != nil {
			return err
		}
	}
	for i, attempt := range state.attempts {
		limited := attempt.status == http.StatusTooManyRequests && attempt.field("error") == "rate_limited"
		if limited != (i >= 10) {
			return fmt.Errorf("attempt %d: %d %s", i+1, attempt.status, attempt.body)
		}
	}
	return nil
}

func (w *world) eachAttemptAudited() error {
	answered := 0
	for _, attempt := range w.adminState().attempts {
		if attempt.status == http.StatusUnauthorized {
			answered++
		}
	}
	rows, err := w.app.FindRecordsByFilter("audit_log", "action = {:a} && ip_hash = {:ip}", "", 0, 0, dbx.Params{"a": admin.ActionLoginFailed, "ip": api.Hash("ip|" + bruteForceIP)})
	if err != nil {
		return err
	}
	if len(rows) != answered || answered == 0 {
		return fmt.Errorf("%d audit rows for %d answered attempts", len(rows), answered)
	}
	return nil
}

func (w *world) natFailures(count int) error {
	if err := w.serve(); err != nil {
		return err
	}
	for range count {
		if err := w.attemptLogin("wrong-secret", "", natIP); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) loginFromOtherIP() error {
	state := w.recordSleeps()
	state.sleeps = nil
	return w.attemptLogin(w.loop().adminSecret, "Organizer", successIP)
}

func (w *world) cookieWithoutDelay() error {
	if w.loop().adminCookie == "" {
		return fmt.Errorf("no cookie: %d %s", w.loop().response.status, w.loop().response.body)
	}
	if sleeps := w.adminState().sleeps; len(sleeps) != 0 {
		return fmt.Errorf("delayed by %v", sleeps)
	}
	return nil
}

func (w *world) trustedProxyHeader() error {
	w.loop()
	w.env["AGENTMARK_TRUSTED_PROXY_HEADERS"] = "X-Forwarded-For"
	return nil
}

func (w *world) failureKeyFor(ip string) error {
	if _, err := w.app.FindFirstRecordByFilter("auth_failures", "kind = 'admin' && key_hash = {:k}", dbx.Params{"k": api.Hash("ip|" + ip)}); err != nil {
		return fmt.Errorf("no admin failure counted for %s", ip)
	}
	return nil
}

func (w *world) failuresPerForwardedIP() error {
	if err := w.attemptLogin("wrong-secret", "", proxyClientIP); err != nil {
		return err
	}
	return w.failureKeyFor(proxyClientIP)
}

func (w *world) trustedProxyUnset() error {
	if w.app != nil {
		_ = w.app.ResetBootstrapState()
		w.app = nil
	}
	routes.ClearGuard(routes.Admin)
	delete(w.env, "AGENTMARK_TRUSTED_PROXY_HEADERS")
	w.dataDir = filepath.Join(w.root, "pb_data_direct")
	if err := os.MkdirAll(w.dataDir, 0o755); err != nil {
		return err
	}
	w.adminState().logs.buf.Reset()
	return w.boot()
}

func (w *world) proxyIPUsed() error {
	if err := w.attemptLogin("wrong-secret", "", proxyClientIP); err != nil {
		return err
	}
	if err := w.failureKeyFor(directClientIP); err != nil {
		return err
	}
	if err := w.failureKeyFor(proxyClientIP); err == nil {
		return fmt.Errorf("the untrusted forwarded IP was counted")
	}
	return w.serverLogSays(amcore.UntrustedProxyLine)
}

func (w *world) secretInURL(target string) error {
	if err := w.serve(); err != nil {
		return err
	}
	secret := strings.TrimPrefix(target, "/admin/login?secret=")
	w.loop().notes["url-secret"] = secret
	var failures []string
	for _, call := range [][2]string{{http.MethodGet, target}, {http.MethodPost, admin.LoginPath + "?secret=" + secret}} {
		rec := w.rawAdmin(call[0], call[1], "", map[string]string{"Origin": loopPublicURL})
		if rec.Code == http.StatusNoContent || strings.Contains(rec.Header().Get("Set-Cookie"), admin.CookieName+"=") {
			failures = append(failures, call[0]+" "+call[1])
		}
	}
	w.loop().notes["url-failures"] = strings.Join(failures, "; ")
	return nil
}

func (w *world) requestLogs() ([]string, error) {
	var urls []string
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		var logs []string
		err := w.app.LogQuery().AndWhere(dbx.Like("data", "/admin")).Select("data").Column(&logs)
		if err == nil && len(logs) >= 2 {
			return logs, nil
		}
		urls = logs
		time.Sleep(200 * time.Millisecond)
	}
	return urls, nil
}

func (w *world) urlSecretRefused() error {
	if failures := w.loop().notes["url-failures"]; failures != "" {
		return fmt.Errorf("accepted as a login: %s", failures)
	}
	logs, err := w.requestLogs()
	if err != nil {
		return err
	}
	if len(logs) == 0 {
		return fmt.Errorf("no request logs were written")
	}
	secret := w.loop().notes["url-secret"]
	for _, entry := range logs {
		if strings.Contains(entry, secret) || strings.Contains(entry, "secret=") {
			return fmt.Errorf("request log holds the query string: %s", entry)
		}
	}
	if strings.Contains(w.adminState().logs.String(), secret) {
		return fmt.Errorf("console log holds the secret")
	}
	return nil
}

func (w *world) validAdminCookie() error {
	if err := w.attemptLogin(w.loop().adminSecret, "Organizer", successIP); err != nil {
		return err
	}
	if w.loop().adminCookie == "" {
		return fmt.Errorf("login failed: %d %s", w.loop().response.status, w.loop().response.body)
	}
	return nil
}

func (w *world) crossSitePost(path, origin string) error {
	w.rawAdmin(http.MethodPost, path, `{"n_tasks":1}`, map[string]string{"Cookie": admin.CookieName + "=" + w.loop().adminCookie, "Origin": origin})
	return nil
}

func (w *world) badOrigin() error {
	res := w.loop().response
	if res.status != http.StatusForbidden || res.field("error") != admin.ErrBadOrigin {
		return fmt.Errorf("got %d %s", res.status, res.body)
	}
	count, err := w.app.CountRecords("sessions")
	if err != nil || count != 0 {
		return fmt.Errorf("a session was created anyway (%d, %v)", count, err)
	}
	return nil
}

func (w *world) clickLogout() error {
	if err := w.validAdminCookie(); err != nil {
		return err
	}
	session, err := w.currentAdminSession()
	if err != nil {
		return err
	}
	w.loop().notes["admin-session"] = session.Id
	rec := w.rawAdmin(http.MethodPost, admin.LogoutPath, "", w.withCookie(w.loop().adminCookie))
	w.loop().notes["logout-cookie"] = rec.Header().Get("Set-Cookie")
	if rec.Code != http.StatusNoContent {
		return fmt.Errorf("logout: %d %s", rec.Code, rec.Body.String())
	}
	return nil
}

func (w *world) logoutClears() error {
	sessionID := w.loop().notes["admin-session"]
	session, err := w.app.FindRecordById("admin_sessions", sessionID)
	if err != nil || !session.GetBool("revoked") {
		return fmt.Errorf("admin session row is not revoked")
	}
	login, err := w.auditHas(admin.ActionLoginOK)
	if err != nil {
		return err
	}
	if login.GetString("admin_session") != sessionID {
		return fmt.Errorf("login audit row lost its admin_session link")
	}
	if cleared := w.loop().notes["logout-cookie"]; !strings.Contains(cleared, "am_admin=;") || !strings.Contains(cleared, "Max-Age=0") {
		return fmt.Errorf("cookie not cleared: %q", cleared)
	}
	res := responseOf(w.rawAdmin(http.MethodGet, "/api/am/admin/sessions", "", w.withCookie(w.loop().adminCookie)))
	if res.status != http.StatusUnauthorized {
		return fmt.Errorf("old cookie still works: %d", res.status)
	}
	if _, err := w.auditHas(admin.ActionLogout); err != nil {
		return err
	}
	return nil
}

func (w *world) adminCreatesFullSession() error {
	if err := w.serve(); err != nil {
		return err
	}
	if err := w.writeInterrupt(interruptTask); err != nil {
		return err
	}
	res, err := w.adminDo(http.MethodPost, "/api/am/admin/sessions", map[string]any{
		"title": "Workshop", "n_tasks": 3, "time_box_min": 75, "seed": "ws-2026-12",
		"tier_mix":   map[string]int{"medium": 2, "hard": 1},
		"interrupts": []map[string]any{{"task_id": interruptTask, "after_min": 30}},
	})
	if err != nil {
		return err
	}
	if res.status != http.StatusCreated && res.status != http.StatusOK {
		return fmt.Errorf("create: %d %s", res.status, res.body)
	}
	tracks, err := w.adminDo(http.MethodPost, "/api/am/admin/sessions", map[string]any{
		"title": "Tracks", "n_tasks": 1, "track_choice": true,
		"tracks": []map[string]any{{"key": "fe", "area": []string{"frontend"}}, {"key": "be", "area": []string{"backend"}}},
	})
	if err != nil {
		return err
	}
	if tracks.status >= 300 {
		return fmt.Errorf("create with tracks: %d %s", tracks.status, tracks.body)
	}
	filtered, err := w.adminDo(http.MethodPost, "/api/am/admin/sessions", map[string]any{
		"title": "Backend", "n_tasks": 1, "tag_filter": map[string][]string{"area": {"backend"}},
	})
	if err != nil {
		return err
	}
	if filtered.status >= 300 {
		return fmt.Errorf("create with tag filter: %d %s", filtered.status, filtered.body)
	}
	session, err := w.app.FindRecordById("sessions", res.field("id"))
	w.loop().session = session
	return err
}

func (w *world) sessionListedDraft() error {
	var listed struct {
		Sessions []struct {
			ID     string `json:"id"`
			Code   string `json:"code"`
			Status string `json:"status"`
		} `json:"sessions"`
	}
	if err := w.adminOK(http.MethodGet, "/api/am/admin/sessions", nil, &listed); err != nil {
		return err
	}
	for _, session := range listed.Sessions {
		if session.ID == w.loop().session.Id {
			if session.Status != "draft" || !joinCodeShape.MatchString(session.Code) {
				return fmt.Errorf("listed as %s %q", session.Status, session.Code)
			}
			return nil
		}
	}
	return fmt.Errorf("session not listed")
}

func (w *world) sessionLifecycle() error {
	id := w.loop().session.Id
	for _, step := range []struct{ action, status string }{{"open", "open"}, {"stop", "stopped"}, {"open", "open"}, {"close", "closed"}} {
		if err := w.adminOK(http.MethodPost, "/api/am/admin/sessions/"+id+"/"+step.action, nil, nil); err != nil {
			return err
		}
		session, err := w.refreshSession()
		if err != nil {
			return err
		}
		if session.GetString("status") != step.status {
			return fmt.Errorf("after %s the status is %q", step.action, session.GetString("status"))
		}
	}
	return nil
}

func (w *world) lifecycleAudited() error {
	for _, action := range []string{"session.create", "session.open", "session.stop", "session.close"} {
		record, err := w.app.FindFirstRecordByFilter("audit_log", "action = {:a} && target = {:t}", dbx.Params{"a": action, "t": "sessions/" + w.loop().session.Id})
		if err != nil {
			return fmt.Errorf("no %s audit row", action)
		}
		after := fmt.Sprint(record.Get("after"))
		if after == "" || after == "null" || after == "<nil>" {
			return fmt.Errorf("%s has no after value", action)
		}
		if before := fmt.Sprint(record.Get("before")); action != "session.create" && (before == "" || before == "null" || before == "<nil>") {
			return fmt.Errorf("%s has no before value", action)
		}
	}
	return nil
}

func (w *world) pasteRoster(text string) error {
	if err := w.serve(); err != nil {
		return err
	}
	if err := w.openLoopSession(loopSessionCode); err != nil {
		return err
	}
	res, err := w.adminDo(http.MethodPost, "/api/am/admin/sessions/"+w.loop().session.Id+"/roster", map[string]string{"paste": strings.ReplaceAll(text, `\n`, "\n")})
	w.loop().response = res
	w.personFor("ada@example.com", "Ada L.")
	return err
}

func (w *world) rosterImportResult() error {
	var result admin.ImportResult
	if err := jsonUnmarshal(w.loop().response.body, &result); err != nil {
		return fmt.Errorf("import: %s", w.loop().response.body)
	}
	if result.Added != 1 || len(result.Rejected) != 1 || result.Rejected[0].Line != 3 || result.Rejected[0].Reason != "missing email" {
		return fmt.Errorf("import result %+v", result)
	}
	return nil
}

func (w *world) rosterRows() ([]map[string]any, error) {
	var listed struct {
		Roster []map[string]any `json:"participants"`
	}
	if err := w.adminOK(http.MethodGet, "/api/am/admin/sessions/"+w.loop().session.Id+"/roster", nil, &listed); err != nil {
		return nil, err
	}
	return listed.Roster, nil
}

func (w *world) rosterListing() error {
	if err := w.joined(w.person("Ada")); err != nil {
		return err
	}
	rows, err := w.rosterRows()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row["email"] != "ada@example.com" {
			continue
		}
		devices, _ := row["devices"].([]any)
		if row["claimed"] != true || len(devices) != 1 || row["last_seen"] == nil {
			return fmt.Errorf("roster row %v", row)
		}
		return nil
	}
	return fmt.Errorf("Ada is not on the roster: %v", rows)
}

func (w *world) revokeAdaDevice() error {
	participant, err := w.participantRecord(w.person("Ada"))
	if err != nil {
		return err
	}
	device, err := w.app.FindFirstRecordByFilter("devices", "participant = {:p}", dbx.Params{"p": participant.Id})
	if err != nil {
		return err
	}
	return w.adminOK(http.MethodPost, "/api/am/admin/devices/"+device.Id+"/revoke", map[string]string{}, nil)
}

func (w *world) revokedCLI() error {
	if _, err := w.runCLI(w.person("Ada"), "", "", "status"); err != nil {
		return err
	}
	if err := w.cliFailsWith("device revoked"); err != nil {
		return err
	}
	_, err := w.auditHas("device.revoke")
	return err
}

func (w *world) sessionRunning(string) error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	return w.started(w.person("Ada"))
}

func (w *world) monitorRows() error {
	var view struct {
		Participants []map[string]any `json:"participants"`
	}
	if err := w.adminOK(http.MethodGet, "/api/am/admin/sessions/"+w.loop().session.Id+"/monitor", nil, &view); err != nil {
		return err
	}
	for _, row := range view.Participants {
		if row["display_name"] != "Ada L." {
			continue
		}
		tasks, _ := row["tasks"].([]any)
		if row["claimed"] != true || row["run_status"] != "running" || len(tasks) != 3 {
			return fmt.Errorf("monitor row %v", row)
		}
		task, _ := tasks[0].(map[string]any)
		for _, field := range []string{"status", "cost_usd", "active_agents", "flags"} {
			if _, ok := task[field]; !ok {
				return fmt.Errorf("monitor task lacks %s: %v", field, task)
			}
		}
		if _, ok := row["last_event_at"]; !ok {
			return fmt.Errorf("monitor row lacks last activity: %v", row)
		}
		return nil
	}
	return fmt.Errorf("Ada is not on the monitor: %v", view.Participants)
}

func (w *world) purgeAt() (string, error) {
	var view struct {
		PurgeAt *time.Time `json:"purge_at"`
	}
	if err := w.adminOK(http.MethodGet, "/api/am/admin/sessions/"+w.loop().session.Id, nil, &view); err != nil {
		return "", err
	}
	if view.PurgeAt == nil {
		return "", nil
	}
	return view.PurgeAt.UTC().Format(time.RFC3339), nil
}

func (w *world) setRetention(days int) error {
	if err := w.serve(); err != nil {
		return err
	}
	if err := w.openSessionWith(map[string]any{"closes_at": time.Now().UTC().Add(4 * time.Hour)}); err != nil {
		return err
	}
	before, err := w.purgeAt()
	if err != nil {
		return err
	}
	w.loop().notes["purge-before"] = before
	return w.adminOK(http.MethodPatch, "/api/am/admin/sessions/"+w.loop().session.Id, map[string]any{"retention_days": days}, nil)
}

func (w *world) purgeDateUpdated() error {
	after, err := w.purgeAt()
	if err != nil {
		return err
	}
	if after == "" || after == w.loop().notes["purge-before"] {
		return fmt.Errorf("purge date %q did not change from %q", after, w.loop().notes["purge-before"])
	}
	session, _ := w.refreshSession()
	want := session.GetDateTime("closes_at").Time().Add(14 * 24 * time.Hour).UTC().Format(time.RFC3339)
	if after != want {
		return fmt.Errorf("purge date %s, want %s", after, want)
	}
	return nil
}

func (w *world) adminDeletesAda() error {
	ada := w.person("Ada")
	if err := w.started(ada); err != nil {
		return err
	}
	participant, err := w.participantRecord(ada)
	if err != nil {
		return err
	}
	w.loop().notes["ada-id"] = participant.Id
	res, err := w.adminDo(http.MethodDelete, "/api/am/admin/participants/"+participant.Id, map[string]string{"confirm": "Ada L.", "reason": "asked by email"})
	if err != nil {
		return err
	}
	if res.status != http.StatusAccepted {
		return fmt.Errorf("delete: %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) adminDeleteAudited() error {
	id := w.loop().notes["ada-id"]
	record, err := w.app.FindFirstRecordByFilter("audit_log", "action = 'participant.delete' && target = {:t}", dbx.Params{"t": "participants/" + id})
	if err != nil {
		return fmt.Errorf("no participant.delete audit row for %s", id)
	}
	raw, _ := json.Marshal(record.FieldsData())
	for _, personal := range []string{"ada@example.com", "Ada L."} {
		if strings.Contains(string(raw), personal) {
			return fmt.Errorf("audit row keeps %q", personal)
		}
	}
	participant, err := w.app.FindRecordById("participants", id)
	if err != nil || !participant.GetBool("deleted") {
		return fmt.Errorf("participant is not tombstoned")
	}
	if _, err := w.app.FindFirstRecordByFilter("jobs", "kind = 'purge'", nil); err != nil {
		return fmt.Errorf("no purge job queued")
	}
	return pendingUntil("T4 runs the purge job")()
}

func (w *world) auditFilter() error {
	if err := w.validAdminCookie(); err != nil {
		return err
	}
	if err := w.openLoopSession(loopSessionCode); err != nil {
		return err
	}
	target := "sessions/" + w.loop().session.Id
	var page struct {
		Audit []admin.AuditRow `json:"audit"`
	}
	if err := w.adminOK(http.MethodGet, admin.AuditPath+"?action=session.open&target="+target, nil, &page); err != nil {
		return err
	}
	if len(page.Audit) != 1 {
		return fmt.Errorf("filter returned %d rows", len(page.Audit))
	}
	row := page.Audit[0]
	if row.Actor != "Organizer" || row.Action != "session.open" || row.Target != target || row.Created == "" {
		return fmt.Errorf("audit row %+v", row)
	}
	raw, _ := json.Marshal(row)
	if !strings.Contains(string(raw), `"reason"`) {
		return fmt.Errorf("audit row has no reason field: %s", raw)
	}
	return nil
}

func (w *world) auditImmutable() error {
	for _, route := range routes.All() {
		if strings.HasPrefix(route.Path, admin.AuditPath) && route.Method != http.MethodGet {
			return fmt.Errorf("audit route %s %s can change rows", route.Method, route.Path)
		}
	}
	collection, err := w.app.FindCollectionByNameOrId("audit_log")
	if err != nil {
		return err
	}
	if collection.CreateRule != nil || collection.UpdateRule != nil || collection.DeleteRule != nil {
		return fmt.Errorf("audit_log has a public write rule")
	}
	row, err := w.auditHas(admin.ActionLoginOK)
	if err != nil {
		return err
	}
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		res := responseOf(w.rawAdmin(method, "/api/collections/audit_log/records/"+row.Id, `{"action":"x"}`, w.withCookie(w.loop().adminCookie)))
		if res.status < 400 {
			return fmt.Errorf("%s audit row: %d", method, res.status)
		}
	}
	return nil
}
