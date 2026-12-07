package acceptance

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

const (
	bruteForceIP = "203.0.113.7"
	successIP    = "203.0.113.8"
	natIP        = "203.0.113.50"
)

func (w *world) registerIdentity(sc *godog.ScenarioContext) {
	sc.Step(`^session "([^"]*)" is open$`, w.sessionIsOpen)
	sc.Step(`^the roster contains "([^"]*)" as "([^"]*)" and "([^"]*)" as "([^"]*)"$`, w.rosterOfTwo)
	sc.Step(`^I run "agentmark join ([^"]*)" and enter "([^"]*)"$`, w.joinInteractively)
	sc.Step(`^the server returns a device token starting with "([^"]*)"$`, w.tokenStartsWith)
	sc.Step(`^the token is stored in "\$XDG_CONFIG_HOME/agentmark/config.json" with mode 0600$`, w.tokenFileMode)
	sc.Step(`^the server stores only the SHA-256 of the token$`, w.onlyTokenHashStored)
	sc.Step(`^the roster row "([^"]*)" has claimed_at set$`, w.rowClaimed)
	sc.Step(`^the feed shows "([^"]*)"$`, w.feedHas)
	sc.Step(`^I join with "([^"]*)"$`, w.joinWithEmail)
	sc.Step(`^I am joined as "([^"]*)"$`, w.joinedAs)
	sc.Step(`^I join "([^"]*)" with "([^"]*)"$`, w.joinViaAPI)
	sc.Step(`^(?:I|she|he|it) gets? (\d+) "([^"]*)"$`, w.lastResponseIs)
	sc.Step(`^I get (\d+) "([^"]*)" with the same message$`, w.sameMessage)
	sc.Step(`^I joined as "([^"]*)" on this device$`, w.joinedOnThisDevice)
	sc.Step(`^I run "agentmark join ([^"]*)" again$`, w.joinAgain)
	sc.Step(`^no new device token is issued$`, w.noNewToken)
	sc.Step(`^the CLI prints "([^"]*)"$`, w.cliPrints)
	sc.Step(`^"([^"]*)" is claimed on laptop A$`, w.claimedOnLaptopA)
	sc.Step(`^I join as "([^"]*)" from laptop B$`, w.joinFromLaptopB)
	sc.Step(`^I get 202 "link_required" and the CLI tells me to run "agentmark link" on laptop A$`, w.linkRequiredMessage)
	sc.Step(`^I run "agentmark link" on laptop A$`, w.linkOnLaptopA)
	sc.Step(`^it prints a one-time code valid for 10 minutes$`, w.linkCodePrinted)
	sc.Step(`^I run "agentmark link <code>" on laptop B$`, w.claimOnLaptopB)
	sc.Step(`^laptop B gets its own device token for the same participant$`, w.laptopBHasToken)
	sc.Step(`^both devices see the same run$`, w.bothDevicesSameRun)
	sc.Step(`^a link code issued 11 minutes ago$`, w.expiredLinkCode)
	sc.Step(`^a link code that was already used$`, w.usedLinkCode)
	sc.Step(`^I claim it$`, w.claimLinkCode)
	sc.Step(`^"([^"]*)" is claimed on a laptop that died$`, w.claimedOnDeadLaptop)
	sc.Step(`^Ada joined from laptop B and got "link_required"$`, w.adaJoinedFromB)
	sc.Step(`^the admin approves the pending device for "([^"]*)"$`, w.adminApprovesDevice)
	sc.Step(`^laptop B receives a device token on its next join attempt$`, w.laptopBJoins)
	sc.Step(`^the audit log records the approval$`, w.auditAction("device.approve"))
	sc.Step(`^Eve claimed "([^"]*)" before Bob$`, w.eveClaimsBob)
	sc.Step(`^the admin resets the claim for "([^"]*)"$`, w.adminResets)
	sc.Step(`^Eve's device tokens are revoked$`, w.eveRevoked)
	sc.Step(`^Bob can join as "([^"]*)"$`, w.bobJoins)
	sc.Step(`^a run already started by Eve is kept for admin review with status "reset" and her board row is removed$`, w.eveRunReset)
	sc.Step(`^Bob runs "agentmark start"$`, w.bobStarts)
	sc.Step(`^he gets a new run with a fresh clock and new assignments, because the one-run index ignores reset runs$`, w.bobHasNewRun)
	sc.Step(`^Ada has started her run$`, w.adaStarted)
	sc.Step(`^Ada calls start again from any device$`, w.adaStartsAgain)
	sc.Step(`^the same run is returned$`, w.sameRunReturned)
	sc.Step(`^the database has exactly one non-reset run for \(session, Ada\) enforced by a partial unique index$`, w.oneRunIndex)
	sc.Step(`^Ada ran "agentmark delete"$`, w.adaDeletes)
	sc.Step(`^she joins "([^"]*)" again with "([^"]*)"$`, w.joinViaAPI)
	sc.Step(`^she gets (\d+) "([^"]*)" and the roster row stays tombstoned$`, w.tombstoneKept)
	sc.Step(`^the admin revoked Ada's device token$`, w.adminRevokedAda)
	sc.Step(`^Ada runs "agentmark status"$`, w.adaRunsStatus)
	sc.Step(`^the CLI exits non-zero with "([^"]*)"$`, w.cliFailsWith)
	sc.Step(`^session "([^"]*)" is closed$`, w.sessionClosed)
	sc.Step(`^Bob joins$`, w.bobJoinsViaAPI)
	sc.Step(`^one IP sends (\d+) failed joins for "([^"]*)" within one minute$`, w.failedJoins)
	sc.Step(`^the 31st gets (\d+) "([^"]*)"$`, w.lastResponseIs)
	sc.Step(`^successful joins from that IP are not counted$`, w.successesNotCounted)
	sc.Step(`^(\d+) participants share one public IP$`, w.participantsBehindNAT)
	sc.Step(`^they all join "([^"]*)" within 2 minutes with correct emails$`, w.natJoins)
	sc.Step(`^every join succeeds$`, w.everyJoinSucceeded)
	sc.Step(`^their later device-authed calls are rate limited per device token, not per IP$`, w.perTokenLimit)
}

func (w *world) sessionIsOpen(code string) error {
	if err := w.serve(); err != nil {
		return err
	}
	return w.openLoopSession(code)
}

func (w *world) rosterOfTwo(emailA, nameA, emailB, nameB string) error {
	return w.importRoster([2]string{emailA, nameA}, [2]string{emailB, nameB})
}

func (w *world) personByEmail(email string) *person {
	for _, p := range w.loop().people {
		if strings.EqualFold(p.email, strings.TrimSpace(email)) {
			return p
		}
	}
	return w.personFor(strings.ToLower(strings.TrimSpace(email)), strings.Split(email, "@")[0])
}

func (w *world) joinInteractively(code, email string) error {
	p := w.personByEmail(email)
	if _, err := w.deviceOf(p, "laptop"); err != nil {
		return err
	}
	result, err := w.runCLI(p, "", email+"\n", "join", "--server", w.loop().url, code)
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("join failed: %s", result.output())
	}
	return nil
}

func (w *world) lastDevice() (*device, error) {
	p := w.loop().last
	if p == nil {
		return nil, fmt.Errorf("no CLI run yet")
	}
	return w.currentDevice(p)
}

func (w *world) tokenStartsWith(prefix string) error {
	d, err := w.lastDevice()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(d.token(), prefix) {
		return fmt.Errorf("token %q lacks prefix %q", d.token()[:min(4, len(d.token()))], prefix)
	}
	return nil
}

func (w *world) tokenFileMode() error {
	d, err := w.lastDevice()
	if err != nil {
		return err
	}
	info, err := os.Stat(d.configPath())
	if err != nil {
		return err
	}
	if info.Mode().Perm() != 0o600 {
		return fmt.Errorf("config mode %o", info.Mode().Perm())
	}
	return nil
}

func (w *world) onlyTokenHashStored() error {
	d, err := w.lastDevice()
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(d.token()))
	record, err := w.app.FindFirstRecordByData("devices", "token_hash", hex.EncodeToString(sum[:]))
	if err != nil {
		return fmt.Errorf("no device row with the token's SHA-256")
	}
	raw, _ := record.MarshalJSON()
	if strings.Contains(string(raw), d.token()) {
		return fmt.Errorf("device row stores the raw token")
	}
	return nil
}

func (w *world) rowClaimed(email string) error {
	record, err := w.participantRecord(w.personByEmail(email))
	if err != nil {
		return err
	}
	if record.GetDateTime("claimed_at").IsZero() {
		return fmt.Errorf("claimed_at not set")
	}
	return nil
}

func (w *world) joinWithEmail(email string) error {
	p := w.personByEmail(email)
	_, err := w.cliJoin(p, "laptop", email)
	return err
}

func (w *world) joinedAs(name string) error {
	if out := w.loop().result.output(); !strings.Contains(out, "as "+name) {
		return fmt.Errorf("CLI output %q lacks %q", out, name)
	}
	return nil
}

func (w *world) joinViaAPI(code, email string) error {
	if err := w.serve(); err != nil {
		return err
	}
	w.apiCall(http.MethodPost, "/api/am/join", "", defaultIP, map[string]string{"code": code, "email": email, "device_name": "api"})
	return nil
}

func (w *world) lastResponseIs(status int, code string) error {
	res := w.loop().response
	if res.status != status || res.field("error") != code {
		return fmt.Errorf("got %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) sameMessage(status int, code string) error {
	l := w.loop()
	if err := w.lastResponseIs(status, code); err != nil {
		return err
	}
	var previous, current map[string]any
	if jsonUnmarshal(l.previous.body, &previous) != nil || jsonUnmarshal(l.response.body, &current) != nil || !reflect.DeepEqual(previous, current) {
		return fmt.Errorf("bodies differ: %s vs %s", l.previous.body, l.response.body)
	}
	return nil
}

func (w *world) joinedOnThisDevice(email string) error {
	p := w.personByEmail(email)
	if _, err := w.deviceOf(p, "laptop"); err != nil {
		return err
	}
	if err := w.joined(p); err != nil {
		return err
	}
	w.loop().notes["token"] = p.current.token()
	return nil
}

func (w *world) joinAgain(code string) error {
	p := w.loop().last
	_, err := w.runCLI(p, "", "", "join", code)
	return err
}

func (w *world) noNewToken() error {
	l := w.loop()
	p := l.last
	if p.current.token() != l.notes["token"] {
		return fmt.Errorf("token changed")
	}
	participant, err := w.participantRecord(p)
	if err != nil {
		return err
	}
	devices, err := w.app.FindRecordsByFilter("devices", "participant = {:p}", "", 0, 0, dbx.Params{"p": participant.Id})
	if err != nil || len(devices) != 1 {
		return fmt.Errorf("devices = %d, %v", len(devices), err)
	}
	return nil
}

func (w *world) cliPrints(text string) error {
	if out := w.loop().result.output(); !strings.Contains(out, text) {
		return fmt.Errorf("CLI output %q lacks %q", out, text)
	}
	return nil
}

func (w *world) claimedOnLaptopA(email string) error {
	p := w.personByEmail(email)
	result, err := w.cliJoin(p, "laptop A", email)
	if err != nil || result.code != 0 {
		return fmt.Errorf("join on laptop A: %v %s", err, result.output())
	}
	return nil
}

func (w *world) joinFromLaptopB(email string) error {
	_, err := w.cliJoin(w.personByEmail(email), "laptop B", email)
	return err
}

func (w *world) linkRequiredMessage() error {
	l := w.loop()
	if err := w.cliPrints("agentmark link"); err != nil {
		return err
	}
	if l.last.current.token() != "" {
		return fmt.Errorf("laptop B got a token without linking")
	}
	res := w.apiCall(http.MethodPost, "/api/am/join", "", defaultIP, map[string]string{"code": l.session.GetString("code"), "email": l.last.email})
	if res.status != http.StatusAccepted || res.field("error") != "link_required" {
		return fmt.Errorf("join answered %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) linkOnLaptopA() error {
	p := w.loop().last
	if _, err := w.deviceOf(p, "laptop A"); err != nil {
		return err
	}
	result, err := w.runCLI(p, "", "", "link")
	if err != nil {
		return err
	}
	match := linkCodeR.FindStringSubmatch(result.stdout)
	if match == nil {
		return fmt.Errorf("no link code in %q", result.output())
	}
	w.loop().notes["link"] = match[1]
	return nil
}

func (w *world) linkCodePrinted() error { return w.cliPrints("valid for 10 minutes") }

func (w *world) claimOnLaptopB() error {
	p := w.loop().last
	if _, err := w.deviceOf(p, "laptop B"); err != nil {
		return err
	}
	result, err := w.runCLI(p, "", "", "link", "--server", w.loop().url, w.loop().notes["link"])
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("claim failed: %s", result.output())
	}
	return nil
}

func (w *world) laptopBHasToken() error {
	p := w.loop().last
	a, b := p.devices["laptop A"].token(), p.devices["laptop B"].token()
	if b == "" || a == b {
		return fmt.Errorf("laptop B token missing or shared")
	}
	participant, err := w.participantRecord(p)
	if err != nil {
		return err
	}
	devices, _ := w.app.FindRecordsByFilter("devices", "participant = {:p} && revoked = false", "", 0, 0, dbx.Params{"p": participant.Id})
	if len(devices) != 2 {
		return fmt.Errorf("participant has %d live devices", len(devices))
	}
	return nil
}

func (w *world) bothDevicesSameRun() error {
	p := w.loop().last
	if _, err := w.deviceOf(p, "laptop A"); err != nil {
		return err
	}
	first, err := w.deviceAPI(p, http.MethodPost, "/api/am/start", map[string]string{})
	if err != nil {
		return err
	}
	if _, err := w.deviceOf(p, "laptop B"); err != nil {
		return err
	}
	second, err := w.deviceAPI(p, http.MethodPost, "/api/am/start", map[string]string{})
	if err != nil {
		return err
	}
	if first.status != http.StatusOK || runID(first) == "" || runID(first) != runID(second) {
		return fmt.Errorf("runs differ: %s / %s", first.body, second.body)
	}
	return nil
}

func runID(res apiResult) string {
	var decoded struct {
		Run struct {
			ID string `json:"id"`
		} `json:"run"`
	}
	_ = jsonUnmarshal(res.body, &decoded)
	return decoded.Run.ID
}

func (w *world) issueLinkCode() (string, error) {
	p := w.person("Ada")
	if err := w.joined(p); err != nil {
		return "", err
	}
	res, err := w.deviceAPI(p, http.MethodPost, "/api/am/link", struct{}{})
	if err != nil {
		return "", err
	}
	code := res.field("link_code")
	if code == "" {
		return "", fmt.Errorf("link: %d %s", res.status, res.body)
	}
	return code, nil
}

func (w *world) expiredLinkCode() error {
	code, err := w.issueLinkCode()
	if err != nil {
		return err
	}
	rows, err := w.app.FindRecordsByFilter("link_codes", "used = false", "-created", 1, 0)
	if err != nil || len(rows) == 0 {
		return fmt.Errorf("link code row missing")
	}
	rows[0].Set("expires", time.Now().UTC().Add(-time.Minute))
	w.loop().notes["claim"] = code
	return w.app.Save(rows[0])
}

func (w *world) usedLinkCode() error {
	code, err := w.issueLinkCode()
	if err != nil {
		return err
	}
	w.loop().notes["claim"] = code
	if res := w.apiCall(http.MethodPost, "/api/am/link/claim", "", defaultIP, map[string]string{"code": code}); res.status != http.StatusOK {
		return fmt.Errorf("first claim: %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) claimLinkCode() error {
	w.apiCall(http.MethodPost, "/api/am/link/claim", "", defaultIP, map[string]string{"code": w.loop().notes["claim"]})
	return nil
}

func (w *world) claimedOnDeadLaptop(email string) error {
	result, err := w.cliJoin(w.personByEmail(email), "dead laptop", email)
	if err != nil || result.code != 0 {
		return fmt.Errorf("join: %v %s", err, result.output())
	}
	return nil
}

func (w *world) adaJoinedFromB() error {
	if err := w.joinFromLaptopB(w.person("Ada").email); err != nil {
		return err
	}
	return w.cliPrints("agentmark link")
}

func (w *world) participantID(display string) (string, error) {
	record, err := w.app.FindFirstRecordByFilter("participants", "session = {:s} && display_name = {:d}", dbx.Params{"s": w.loop().session.Id, "d": display})
	if err != nil {
		return "", fmt.Errorf("no participant %q", display)
	}
	return record.Id, nil
}

func (w *world) adminApprovesDevice(display string) error {
	id, err := w.participantID(display)
	if err != nil {
		return err
	}
	return w.adminOK(http.MethodPost, "/api/am/admin/participants/"+id+"/approve-device", nil, nil)
}

func (w *world) laptopBJoins() error {
	p := w.person("Ada")
	result, err := w.cliJoin(p, "laptop B", p.email)
	if err != nil {
		return err
	}
	if result.code != 0 || p.current.token() == "" {
		return fmt.Errorf("laptop B join: %s", result.output())
	}
	return nil
}

func (w *world) auditAction(action string) func() error {
	return func() error {
		_, err := w.auditHas(action)
		return err
	}
}

func (w *world) eveClaimsBob(email string) error {
	eve := w.person("Eve")
	eve.email = email
	if err := w.started(eve); err != nil {
		return err
	}
	run, err := w.activeRun(eve)
	if err != nil {
		return err
	}
	w.loop().notes["eve-run"] = run.Id
	participant, err := w.participantRecord(eve)
	if err != nil {
		return err
	}
	return saveRecord(w.app, "board_rows", map[string]any{"session": w.loop().session.Id, "run": run.Id, "display_name": participant.GetString("display_name"), "total": 10})
}

func (w *world) adminResets(display string) error {
	id, err := w.participantID(display)
	if err != nil {
		return err
	}
	return w.adminOK(http.MethodPost, "/api/am/admin/participants/"+id+"/reset", nil, nil)
}

func (w *world) eveRevoked() error {
	result, err := w.runCLI(w.person("Eve"), "", "", "status")
	if err != nil {
		return err
	}
	if result.code == 0 || !strings.Contains(result.stderr, "device revoked") {
		return fmt.Errorf("Eve's status: %d %s", result.code, result.output())
	}
	return nil
}

func (w *world) bobJoins(email string) error {
	bob := w.person("Bob")
	result, err := w.cliJoin(bob, "laptop", email)
	if err != nil || result.code != 0 || bob.current.token() == "" {
		return fmt.Errorf("Bob join: %v %s", err, result.output())
	}
	return nil
}

func (w *world) eveRunReset() error {
	run, err := w.app.FindRecordById("runs", w.loop().notes["eve-run"])
	if err != nil {
		return err
	}
	if run.GetString("status") != "reset" {
		return fmt.Errorf("Eve's run status %q", run.GetString("status"))
	}
	rows, _ := w.app.FindRecordsByFilter("board_rows", "session = {:s}", "", 0, 0, dbx.Params{"s": w.loop().session.Id})
	if len(rows) != 0 {
		return fmt.Errorf("%d board rows left", len(rows))
	}
	return nil
}

func (w *world) bobStarts() error {
	result, err := w.runCLI(w.person("Bob"), "", "", "start")
	if err != nil || result.code != 0 {
		return fmt.Errorf("Bob start: %v %s", err, result.output())
	}
	return nil
}

func (w *world) bobHasNewRun() error {
	runs, err := w.runsOf(w.person("Bob"))
	if err != nil {
		return err
	}
	if len(runs) != 2 {
		return fmt.Errorf("runs: %d", len(runs))
	}
	slices.SortFunc(runs, func(a, b *core.Record) int { return strings.Compare(a.GetString("status"), b.GetString("status")) })
	if runs[0].GetString("status") != "reset" || runs[1].GetString("status") != "running" {
		return fmt.Errorf("runs: %s, %s", runs[0].GetString("status"), runs[1].GetString("status"))
	}
	if runs[1].GetDateTime("started_at").Time().Before(runs[0].GetDateTime("started_at").Time()) {
		return fmt.Errorf("clock not fresh")
	}
	old, _ := w.assignmentsOf(runs[0])
	fresh, _ := w.assignmentsOf(runs[1])
	if len(fresh) == 0 || len(old) == 0 || fresh[0].Id == old[0].Id || fresh[0].GetString("root_commit") == old[0].GetString("root_commit") {
		return fmt.Errorf("assignments were reused")
	}
	return nil
}

func (w *world) adaStarted() error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	return w.started(w.person("Ada"))
}

func (w *world) adaStartsAgain() error {
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	w.loop().notes["run"] = run.Id
	_, err = w.deviceAPI(w.person("Ada"), http.MethodPost, "/api/am/start", map[string]string{})
	return err
}

func (w *world) sameRunReturned() error {
	if id := runID(w.loop().response); id != w.loop().notes["run"] {
		return fmt.Errorf("start returned run %q, want %q", id, w.loop().notes["run"])
	}
	return nil
}

func (w *world) oneRunIndex() error {
	ada := w.person("Ada")
	runs, err := w.runsOf(ada)
	if err != nil || len(runs) != 1 {
		return fmt.Errorf("runs = %d %v", len(runs), err)
	}
	participant, _ := w.participantRecord(ada)
	err = saveRecord(w.app, "runs", map[string]any{"session": w.loop().session.Id, "participant": participant.Id, "status": "running"})
	if err == nil {
		return fmt.Errorf("a second non-reset run was accepted")
	}
	return nil
}

func (w *world) adaDeletes() error {
	ada := w.person("Ada")
	if err := w.joined(ada); err != nil {
		return err
	}
	result, err := w.runCLI(ada, "", "DELETE\n", "delete")
	if err != nil || result.code != 0 {
		return fmt.Errorf("delete: %v %s", err, result.output())
	}
	return nil
}

func (w *world) tombstoneKept(status int, code string) error {
	if err := w.lastResponseIs(status, code); err != nil {
		return err
	}
	record, err := w.participantRecord(w.person("Ada"))
	if err != nil || !record.GetBool("deleted") {
		return fmt.Errorf("row not tombstoned")
	}
	return nil
}

func (w *world) adminRevokedAda() error {
	ada := w.person("Ada")
	if err := w.joined(ada); err != nil {
		return err
	}
	participant, err := w.participantRecord(ada)
	if err != nil {
		return err
	}
	device, err := w.app.FindFirstRecordByData("devices", "participant", participant.Id)
	if err != nil {
		return err
	}
	return w.adminOK(http.MethodPost, "/api/am/admin/devices/"+device.Id+"/revoke", nil, nil)
}

func (w *world) adaRunsStatus() error {
	_, err := w.runCLI(w.person("Ada"), "", "", "status")
	return err
}

func (w *world) cliFailsWith(text string) error {
	result := w.loop().result
	if result.code == 0 || !strings.Contains(result.output(), text) {
		return fmt.Errorf("CLI exit %d output %q", result.code, result.output())
	}
	return nil
}

func (w *world) sessionClosed(string) error {
	return w.adminOK(http.MethodPost, "/api/am/admin/sessions/"+w.loop().session.Id+"/close", nil, nil)
}

func (w *world) bobJoinsViaAPI() error {
	return w.joinViaAPI(w.loop().session.GetString("code"), w.person("Bob").email)
}

func (w *world) failedJoins(count int, code string) error {
	for i := 0; i < count; i++ {
		w.apiCall(http.MethodPost, "/api/am/join", "", bruteForceIP, map[string]string{"code": code, "email": "eve" + strconv.Itoa(i) + "@example.com"})
	}
	return nil
}

func (w *world) successesNotCounted() error {
	code := w.loop().session.GetString("code")
	ada := w.person("Ada")
	for i := 0; i < 35; i++ {
		res := w.apiCall(http.MethodPost, "/api/am/join", "", successIP, map[string]string{"code": code, "email": ada.email})
		if res.status != http.StatusOK && res.status != http.StatusAccepted {
			return fmt.Errorf("join %d from a clean IP: %d %s", i+1, res.status, res.body)
		}
	}
	res := w.apiCall(http.MethodPost, "/api/am/join", "", successIP, map[string]string{"code": code, "email": "nobody@example.com"})
	if res.status != http.StatusNotFound {
		return fmt.Errorf("first failure after 35 successes: %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) participantsBehindNAT(count int) error {
	rows := make([][2]string, 0, count)
	for i := 1; i <= count; i++ {
		rows = append(rows, [2]string{fmt.Sprintf("p%02d@example.com", i), fmt.Sprintf("P%02d", i)})
	}
	w.loop().notes["nat"] = strconv.Itoa(count)
	return w.importRoster(rows...)
}

func (w *world) natJoins(code string) error {
	count, _ := strconv.Atoi(w.loop().notes["nat"])
	var failures []string
	for i := 1; i <= count; i++ {
		res := w.apiCall(http.MethodPost, "/api/am/join", "", natIP, map[string]string{"code": code, "email": fmt.Sprintf("p%02d@example.com", i)})
		if res.status != http.StatusOK {
			failures = append(failures, fmt.Sprintf("p%02d: %d", i, res.status))
			continue
		}
		w.loop().notes[fmt.Sprintf("nat-token-%d", i)] = res.field("device_token")
	}
	w.loop().notes["nat-failures"] = strings.Join(failures, ", ")
	return nil
}

func (w *world) everyJoinSucceeded() error {
	if failures := w.loop().notes["nat-failures"]; failures != "" {
		return fmt.Errorf("failed joins: %s", failures)
	}
	return nil
}

func (w *world) perTokenLimit() error {
	first, second := w.loop().notes["nat-token-1"], w.loop().notes["nat-token-2"]
	for i := 0; i < 120; i++ {
		if res := w.apiCall(http.MethodGet, "/api/am/session", first, natIP, nil); res.status != http.StatusOK {
			return fmt.Errorf("call %d: %d", i+1, res.status)
		}
	}
	if res := w.apiCall(http.MethodGet, "/api/am/session", first, natIP, nil); res.status != http.StatusTooManyRequests {
		return fmt.Errorf("121st call: %d", res.status)
	}
	if res := w.apiCall(http.MethodGet, "/api/am/session", second, natIP, nil); res.status != http.StatusOK {
		return fmt.Errorf("another token on the same IP: %d", res.status)
	}
	return nil
}
