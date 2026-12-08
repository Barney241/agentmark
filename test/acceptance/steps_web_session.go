package acceptance

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/websession"
)

var signinLink = regexp.MustCompile(`https?://\S+(/signin/ams_[A-Za-z0-9_-]+)`)

type webBrowser struct {
	client *http.Client
	status int
	header http.Header
	body   string
}

type webSessionWorld struct {
	browsers map[string]*webBrowser
	link     string
	pairCode string
	last     *webBrowser
}

func (w *world) webSession() *webSessionWorld {
	if w.webSessionState == nil {
		w.webSessionState = &webSessionWorld{browsers: map[string]*webBrowser{}}
	}
	return w.webSessionState
}

func (w *world) browser(name string) (*webBrowser, error) {
	ws := w.webSession()
	if b, ok := ws.browsers[name]; ok {
		return b, nil
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	b := &webBrowser{client: &http.Client{
		Jar:           jar,
		Transport:     loopbackIsSecure{},
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	ws.browsers[name] = b
	return b, nil
}

type loopbackIsSecure struct{}

var secureAttribute = regexp.MustCompile(`(?i);\s*secure\b`)

func (loopbackIsSecure) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil || req.URL.Scheme != "http" {
		return res, err
	}
	if host := req.URL.Hostname(); host != "127.0.0.1" && host != "localhost" {
		return res, err
	}
	cookies := res.Header.Values("Set-Cookie")
	res.Header.Del("Set-Cookie")
	for _, cookie := range cookies {
		res.Header.Add("Set-Cookie", secureAttribute.ReplaceAllString(cookie, ""))
	}
	return res, nil
}

func (w *world) browse(b *webBrowser, method, path string) error {
	req, err := http.NewRequest(method, w.loop().url+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/html,application/json")
	if method != http.MethodGet {
		req.Header.Set("Origin", strings.TrimRight(w.env["AGENTMARK_PUBLIC_URL"], "/"))
	}
	res, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	b.status, b.header, b.body = res.StatusCode, res.Header, string(raw)
	w.webSession().last = b
	return nil
}

func (w *world) browseJSON(b *webBrowser, method, path string, out any) error {
	if err := w.browse(b, method, path); err != nil {
		return err
	}
	if b.status != http.StatusOK {
		return fmt.Errorf("%s %s: %d %s", method, path, b.status, b.body)
	}
	return json.Unmarshal([]byte(b.body), out)
}

func (w *world) registerWebSession(sc *godog.ScenarioContext) {
	sc.Step(`^Ada runs "agentmark open" on a machine without a display$`, w.adaOpens)
	sc.Step(`^the CLI prints a one-time sign-in link and says it works once$`, w.cliPrintedSigninLink)
	sc.Step(`^Ada's browser follows the sign-in link$`, w.followLink("Ada"))
	sc.Step(`^the browser is sent to "([^"]*)" without the code in the address and the response sets "Referrer-Policy: no-referrer"$`, w.redirectedWithoutCode)
	sc.Step(`^Ada's browser shows "([^"]*)" with every assigned task and its folder on "/me"$`, w.meShowsTasks)
	sc.Step(`^the header of every public page in Ada's browser says "Signed in as ([^"]*)"$`, w.headerShowsViewer)
	sc.Step(`^Bob joins with the CLI$`, w.bobJoinsWithCLI)
	sc.Step(`^Bob runs "agentmark start" with the CLI$`, w.bobStartsWithCLI)
	sc.Step(`^Ada's browser is signed in with "agentmark open"$`, w.adaSignedIn)
	sc.Step(`^another browser opens the same sign-in link$`, w.followLink("another"))
	sc.Step(`^that browser gets 410 and a page that says to run "agentmark open" again$`, w.linkRefused)
	sc.Step(`^(\d+) minutes pass before Ada's browser follows the sign-in link$`, w.followLate)
	sc.Step(`^Ada presses "Sign out" in her browser$`, w.adaSignsOut)
	sc.Step(`^Ada's browser is signed out and "/me" asks her to run "agentmark open"$`, w.adaSignedOut)
	sc.Step(`^the admin revokes Ada's device$`, w.adminRevokedAda)
	sc.Step(`^Ada ran "agentmark open" and kept the sign-in link$`, w.adaOpens)
	sc.Step(`^a browser on the join page for "([^"]*)" got a pair code$`, w.joinPageGotPairCode)
	sc.Step(`^the browser's pairing status is "([^"]*)"$`, w.pairingStatusIs)
	sc.Step(`^Cara runs the join page's command "agentmark join --pair" with the name "([^"]*)"$`, w.caraJoinsWithPair)
	sc.Step(`^the browser's pairing status turns "([^"]*)" for "([^"]*)" and "/me" shows "([^"]*)"$`, w.pairingSignedIn)
	sc.Step(`^the pair code no longer signs anyone in$`, w.pairCodeSpent)
	sc.Step(`^Dan joins "([^"]*)" by name as "([^"]*)" without a pair code$`, w.danJoinsWithoutPair)
	sc.Step(`^no browser pairing was bound$`, w.noPairingBound)
	sc.Step(`^I run the join page's install command for "([^"]*)"$`, w.installWithPairCode)
	sc.Step(`^Cara runs the join page's command "agentmark join --pair" with the taken name "([^"]*)"$`, w.caraJoinsWithTakenName)
	sc.Step(`^the CLI says to try another name with the same pair code$`, w.retryKeepsPairCode)
	sc.Step(`^the pair code has expired$`, w.pairCodeExpired)
	sc.Step(`^Ada runs the join page's command "agentmark join --pair" on her joined machine$`, w.adaJoinsAgainWithPair)
	sc.Step(`^Ada runs "agentmark open --pair" with that pair code$`, w.adaOpensWithPair)
	sc.Step(`^Ada runs "agentmark signout --all"$`, w.adaSignsOutEverywhere)
}

func (w *world) caraJoinsWithTakenName(name string) error {
	cara := w.person("Cara")
	if _, err := w.deviceOf(cara, "laptop"); err != nil {
		return err
	}
	result, err := w.runCLI(cara, "", "", "join", "--server", w.loop().url, "--pair", w.webSession().pairCode, "--name", name, w.loop().session.GetString("code"))
	if err != nil {
		return err
	}
	if result.code == 0 {
		return fmt.Errorf("join with a taken name succeeded: %s", result.output())
	}
	return nil
}

func (w *world) retryKeepsPairCode() error {
	want := fmt.Sprintf("agentmark join --server %s --pair %s --name '<your name>' %s", w.loop().url, w.webSession().pairCode, w.loop().session.GetString("code"))
	return w.cliPrints(want)
}

func (w *world) pairCodeExpired() error {
	_, err := w.app.DB().NewQuery("UPDATE web_pair_codes SET expires = '2000-01-01 00:00:00.000Z'").Execute()
	return err
}

func (w *world) adaJoinsAgainWithPair() error {
	ada := w.person("Ada")
	if err := w.joined(ada); err != nil {
		return err
	}
	result, err := w.runCLI(ada, "", "", "join", "--server", w.loop().url, "--pair", w.webSession().pairCode, w.loop().session.GetString("code"))
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("join again: %s", result.output())
	}
	return nil
}

func (w *world) adaOpensWithPair() error {
	result, err := w.runCLI(w.person("Ada"), "", "", "open", "--pair", w.webSession().pairCode)
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("open --pair: %s", result.output())
	}
	return nil
}

func (w *world) adaSignsOutEverywhere() error {
	result, err := w.runCLI(w.person("Ada"), "", "", "signout", "--all")
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("signout --all: %s", result.output())
	}
	return nil
}

func (w *world) adaOpens() error {
	ada := w.person("Ada")
	if err := w.joined(ada); err != nil {
		return err
	}
	result, err := w.runCLI(ada, "", "", "open")
	if err != nil {
		return err
	}
	match := signinLink.FindStringSubmatch(result.stdout)
	if result.code != 0 || match == nil {
		return fmt.Errorf("agentmark open: %d %q", result.code, result.output())
	}
	w.webSession().link = match[1]
	return nil
}

func (w *world) cliPrintedSigninLink() error {
	out := w.loop().result.stdout
	if w.webSession().link == "" || !strings.Contains(out, "works once") {
		return fmt.Errorf("agentmark open printed %q", out)
	}
	return nil
}

func (w *world) followLink(name string) func() error {
	return func() error {
		b, err := w.browser(name)
		if err != nil {
			return err
		}
		return w.browse(b, http.MethodGet, w.webSession().link)
	}
}

func (w *world) redirectedWithoutCode(target string) error {
	b := w.webSession().last
	if b.status != http.StatusSeeOther || b.header.Get("Location") != target {
		return fmt.Errorf("sign-in answered %d to %q", b.status, b.header.Get("Location"))
	}
	if got := b.header.Get("Referrer-Policy"); got != "no-referrer" {
		return fmt.Errorf("Referrer-Policy %q", got)
	}
	return nil
}

func (w *world) meShowsTasks(name string) error {
	b, err := w.browser("Ada")
	if err != nil {
		return err
	}
	var view websession.MeView
	if err := w.browseJSON(b, http.MethodGet, websession.MeDataPath, &view); err != nil {
		return err
	}
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	assignments, err := w.assignmentsOf(run)
	if err != nil {
		return err
	}
	if view.Name != name || view.Run == nil || len(view.Tasks) != len(assignments) || len(assignments) == 0 {
		return fmt.Errorf("/me shows %q with %d tasks, want %q with %d", view.Name, len(view.Tasks), name, len(assignments))
	}
	code := w.loop().session.GetString("code")
	for _, task := range view.Tasks {
		if want := fmt.Sprintf("agentmark-%s/%d-%s", code, task.Position, task.TaskID); task.Folder != want {
			return fmt.Errorf("task folder %q, want %q", task.Folder, want)
		}
	}
	if err := w.browse(b, http.MethodGet, websession.MePagePath); err != nil {
		return err
	}
	if b.status != http.StatusOK || !strings.Contains(b.body, `name="am:signed-in" content="true"`) {
		return fmt.Errorf("/me page %d is not signed in", b.status)
	}
	return nil
}

func (w *world) headerShowsViewer(name string) error {
	b, err := w.browser("Ada")
	if err != nil {
		return err
	}
	code := w.loop().session.GetString("code")
	want := "Signed in as <strong data-viewer-name>" + html.EscapeString(name) + "</strong>"
	for _, path := range []string{"/", "/join", "/tasks", "/s/" + code, "/me"} {
		if err := w.browse(b, http.MethodGet, path); err != nil {
			return err
		}
		if !strings.Contains(b.body, want) {
			return fmt.Errorf("%s lacks %q", path, want)
		}
	}
	anonymous, err := w.browser("anonymous")
	if err != nil {
		return err
	}
	if err := w.browse(anonymous, http.MethodGet, "/"); err != nil {
		return err
	}
	if strings.Contains(anonymous.body, "Signed in as") {
		return fmt.Errorf("a browser without a cookie shows a signed-in header")
	}
	return nil
}

func (w *world) bobJoinsWithCLI() error {
	bob := w.person("Bob")
	result, err := w.cliJoin(bob, "laptop", bob.email)
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("join: %s", result.output())
	}
	return nil
}

func (w *world) bobStartsWithCLI() error {
	result, err := w.runCLI(w.person("Bob"), "", "", "start")
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("start: %s", result.output())
	}
	return nil
}

func (w *world) adaSignedIn() error {
	if err := w.adaOpens(); err != nil {
		return err
	}
	if err := w.followLink("Ada")(); err != nil {
		return err
	}
	return w.redirectedWithoutCode(websession.MePagePath)
}

func (w *world) linkRefused() error {
	b := w.webSession().last
	if b.status != http.StatusGone || !strings.Contains(b.body, "agentmark open") {
		return fmt.Errorf("sign-in link answered %d", b.status)
	}
	if len(b.header.Values("Set-Cookie")) != 0 {
		return fmt.Errorf("a refused link set cookies")
	}
	return nil
}

func (w *world) followLate(minutes int) error {
	w.advance(time.Duration(minutes) * time.Minute)
	return w.followLink("late")()
}

func (w *world) adaSignsOut() error {
	b, err := w.browser("Ada")
	if err != nil {
		return err
	}
	if err := w.browse(b, http.MethodPost, websession.SignoutPath); err != nil {
		return err
	}
	if b.status != http.StatusSeeOther {
		return fmt.Errorf("sign out answered %d %s", b.status, b.body)
	}
	return nil
}

func (w *world) adaSignedOut() error {
	b, err := w.browser("Ada")
	if err != nil {
		return err
	}
	if err := w.browse(b, http.MethodGet, websession.MeDataPath); err != nil {
		return err
	}
	if b.status != http.StatusUnauthorized {
		return fmt.Errorf("signed-out browser still reads its session: %d", b.status)
	}
	if err := w.browse(b, http.MethodGet, websession.MePagePath); err != nil {
		return err
	}
	if !strings.Contains(b.body, "Run <code>agentmark open</code>") || strings.Contains(b.body, "Signed in as") {
		return fmt.Errorf("signed-out /me page does not ask to run agentmark open")
	}
	return nil
}

func (w *world) ensureWebServer() error {
	if w.installState != nil {
		return w.ensureInstallServer()
	}
	return w.serve()
}

func (w *world) joinPageGotPairCode(code string) error {
	if err := w.ensureWebServer(); err != nil {
		return err
	}
	b, err := w.browser("join page")
	if err != nil {
		return err
	}
	if err := w.browse(b, http.MethodGet, "/join/"+url.PathEscape(code)); err != nil {
		return err
	}
	if b.status != http.StatusOK || !strings.Contains(b.body, "data-pair-status") {
		return fmt.Errorf("join page %d lacks the pairing status", b.status)
	}
	var pairing websession.PairingCode
	if err := w.browseJSON(b, http.MethodPost, websession.PairingPath, &pairing); err != nil {
		return err
	}
	if !strings.HasPrefix(pairing.PairCode, websession.PairCodePrefix) {
		return fmt.Errorf("pair code lacks its prefix")
	}
	w.webSession().pairCode = pairing.PairCode
	return nil
}

func (w *world) pairingState() (websession.PairingState, error) {
	var state websession.PairingState
	b, err := w.browser("join page")
	if err != nil {
		return state, err
	}
	return state, w.browseJSON(b, http.MethodGet, websession.PairingPath, &state)
}

func (w *world) pairingStatusIs(status string) error {
	state, err := w.pairingState()
	if err != nil {
		return err
	}
	if state.Status != status {
		return fmt.Errorf("pairing status %q, want %q", state.Status, status)
	}
	return nil
}

func (w *world) caraJoinsWithPair(name string) error {
	cara := w.person("Cara")
	if _, err := w.deviceOf(cara, "laptop"); err != nil {
		return err
	}
	result, err := w.runCLI(cara, "", "", "join", "--server", w.loop().url, "--pair", w.webSession().pairCode, "--name", name, w.loop().session.GetString("code"))
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("join --pair: %s", result.output())
	}
	return nil
}

func (w *world) pairingSignedIn(status, name, shown string) error {
	state, err := w.pairingState()
	if err != nil {
		return err
	}
	if state.Status != status || state.Name != name {
		return fmt.Errorf("pairing state %+v", state)
	}
	b, err := w.browser("join page")
	if err != nil {
		return err
	}
	var view websession.MeView
	if err := w.browseJSON(b, http.MethodGet, websession.MeDataPath, &view); err != nil {
		return err
	}
	if view.Name != shown {
		return fmt.Errorf("/me shows %q", view.Name)
	}
	return nil
}

func (w *world) pairCodeSpent() error {
	res, err := w.deviceAPI(w.person("Cara"), http.MethodPost, websession.OpenPath, map[string]string{"pair": w.webSession().pairCode})
	if err != nil {
		return err
	}
	var reply websession.OpenResponse
	if res.status != http.StatusOK || json.Unmarshal([]byte(res.body), &reply) != nil || reply.Paired {
		return fmt.Errorf("reused pair code answered %d %s", res.status, res.body)
	}
	sessions, err := w.app.CountRecords("web_sessions")
	if err != nil {
		return err
	}
	if sessions != 1 {
		return fmt.Errorf("%d web sessions after reusing the pair code, want 1", sessions)
	}
	return nil
}

func (w *world) danJoinsWithoutPair(code, name string) error {
	result, err := w.joinByName(w.person("Dan"), "laptop", code, name)
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("join: %s", result.output())
	}
	return nil
}

func (w *world) noPairingBound() error {
	bound, err := w.app.FindRecordsByFilter("web_pairings", "participant != ''", "", 0, 0)
	if err != nil {
		return err
	}
	if len(bound) != 0 {
		return fmt.Errorf("%d pairings bound", len(bound))
	}
	return nil
}

func (w *world) installWithPairCode(name string) error {
	iw := w.install()
	command := fmt.Sprintf("curl -fsSL %s/install.sh | AGENTMARK_PAIR=%s sh -s %s '%s'", iw.publicURL, w.webSession().pairCode, iw.sessionCode, name)
	return w.runInstallCommand(command)
}
