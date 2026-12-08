package acceptance

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
)

func (w *world) registerNameJoin(sc *godog.ScenarioContext) {
	sc.Step(`^I run "agentmark join ([^"]*)" and enter the name "([^"]*)"$`, w.joinByNameAtPrompt)
	sc.Step(`^the session has a participant "([^"]*)" with no email, claimed on this device$`, w.namedParticipantClaimed)
	sc.Step(`^"([^"]*)" joined by name on laptop A$`, w.joinedByNameOnLaptopA)
	sc.Step(`^someone joins "([^"]*)" by name as "([^"]*)" from laptop B$`, w.joinByNameFromLaptopB)
	sc.Step(`^they get 409 "name_taken" with a hint to add a surname initial or run "agentmark link"$`, w.nameTakenWithHint)
	sc.Step(`^no device token is issued for laptop B$`, w.laptopBHasNoToken)
	sc.Step(`^they get 409 "name_taken" with a hint to join with "([^"]*)"$`, w.nameTakenWithEmailHint)
	sc.Step(`^the roster row "([^"]*)" is still unclaimed$`, w.rosterRowUnclaimed)
	sc.Step(`^the organizer pre-loaded the name "([^"]*)" with no email$`, w.preloadName)
	sc.Step(`^I join "([^"]*)" by name as "([^"]*)"$`, w.joinByNameViaAPI)
	sc.Step(`^I get 200 and a device token$`, w.joinIssuedToken)
	sc.Step(`^the pre-loaded row "([^"]*)" is claimed instead of a new participant being created$`, w.preloadedRowClaimed)
	sc.Step(`^I post a join for "([^"]*)" with name "([^"]*)" and email "([^"]*)"$`, w.joinWithNameAndEmail)
	sc.Step(`^I post a join for "([^"]*)" with neither name nor email$`, w.joinWithNeither)
}

func (w *world) participantNamed(name string) (*core.Record, error) {
	record, err := api.ParticipantByName(w.app, w.loop().session.Id, name)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, fmt.Errorf("no participant named %q", name)
	}
	return record, nil
}

func (w *world) joinByName(p *person, deviceName, code, name string) (cliResult, error) {
	if _, err := w.deviceOf(p, deviceName); err != nil {
		return cliResult{}, err
	}
	return w.runCLI(p, "", "", "join", "--server", w.loop().url, "--name", name, code)
}

func (w *world) joinByNameAtPrompt(code, name string) error {
	p := w.personFor("", name)
	if _, err := w.deviceOf(p, "laptop"); err != nil {
		return err
	}
	result, err := w.runCLI(p, "", name+"\n", "join", "--server", w.loop().url, code)
	if err != nil {
		return err
	}
	if result.code != 0 || !strings.Contains(result.output(), "Your name") {
		return fmt.Errorf("join by name: %d %s", result.code, result.output())
	}
	return nil
}

func (w *world) namedParticipantClaimed(name string) error {
	record, err := w.participantNamed(name)
	if err != nil {
		return err
	}
	if record.GetString("email") != "" || record.GetDateTime("claimed_at").IsZero() {
		return fmt.Errorf("participant %q has email %q, claimed_at %v", name, record.GetString("email"), record.GetDateTime("claimed_at"))
	}
	d, err := w.lastDevice()
	if err != nil {
		return err
	}
	devices, err := w.app.FindRecordsByFilter("devices", "participant = {:p}", "", 0, 0, dbx.Params{"p": record.Id})
	if err != nil || len(devices) != 1 || d.token() == "" {
		return fmt.Errorf("devices for %q: %d, %v", name, len(devices), err)
	}
	return nil
}

func (w *world) joinedByNameOnLaptopA(name string) error {
	p := w.personFor("", name)
	result, err := w.joinByName(p, "laptop A", w.loop().session.GetString("code"), name)
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("join by name on laptop A: %s", result.output())
	}
	return nil
}

func (w *world) joinByNameFromLaptopB(code, name string) error {
	p := w.personFor("", strings.TrimSpace(name))
	if _, err := w.joinByName(p, "laptop B", code, name); err != nil {
		return err
	}
	w.apiCall(http.MethodPost, "/api/am/join", "", successIP, map[string]string{"code": code, "name": name, "device_name": "laptop B"})
	return nil
}

func (w *world) nameTakenWithHint() error {
	l := w.loop()
	if l.response.status != http.StatusConflict || l.response.field("error") != "name_taken" {
		return fmt.Errorf("join answered %d %s", l.response.status, l.response.body)
	}
	out := l.result.output()
	if l.result.code == 0 || !strings.Contains(out, "surname initial") || !strings.Contains(out, "agentmark link") {
		return fmt.Errorf("CLI exit %d, output %q", l.result.code, out)
	}
	return nil
}

func (w *world) nameTakenWithEmailHint(hint string) error {
	l := w.loop()
	if l.response.status != http.StatusConflict || l.response.field("error") != "name_taken" {
		return fmt.Errorf("join answered %d %s", l.response.status, l.response.body)
	}
	if out := l.result.output(); l.result.code == 0 || !strings.Contains(out, hint) {
		return fmt.Errorf("CLI exit %d, output %q", l.result.code, out)
	}
	return nil
}

func (w *world) rosterRowUnclaimed(email string) error {
	record, err := w.app.FindFirstRecordByFilter("participants", "session = {:s} && email = {:e}", dbx.Params{"s": w.loop().session.Id, "e": email})
	if err != nil {
		return err
	}
	if !record.GetDateTime("claimed_at").IsZero() {
		return fmt.Errorf("%s was claimed at %v", email, record.GetDateTime("claimed_at"))
	}
	devices, err := w.app.CountRecords("devices", dbx.HashExp{"participant": record.Id})
	if err != nil || devices != 0 {
		return fmt.Errorf("%s has %d devices, %v", email, devices, err)
	}
	return nil
}

func (w *world) laptopBHasNoToken() error {
	if token := w.loop().last.devices["laptop B"].token(); token != "" {
		return fmt.Errorf("laptop B got a device token")
	}
	if w.loop().response.field("device_token") != "" {
		return fmt.Errorf("the join response carries a device token")
	}
	return nil
}

func (w *world) preloadName(name string) error {
	if err := w.adminOK(http.MethodPost, "/api/am/admin/sessions/"+w.loop().session.Id+"/roster", map[string]string{"paste": "," + name}, nil); err != nil {
		return err
	}
	record, err := w.participantNamed(name)
	if err != nil {
		return err
	}
	w.loop().notes["preloaded"] = record.Id
	return nil
}

func (w *world) joinByNameViaAPI(code, name string) error {
	w.apiCall(http.MethodPost, "/api/am/join", "", defaultIP, map[string]string{"code": code, "name": name, "device_name": "api"})
	return nil
}

func (w *world) joinIssuedToken() error {
	res := w.loop().response
	if res.status != http.StatusOK || !strings.HasPrefix(res.field("device_token"), "amd_") {
		return fmt.Errorf("join answered %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) preloadedRowClaimed(name string) error {
	record, err := w.participantNamed(name)
	if err != nil {
		return err
	}
	if record.Id != w.loop().notes["preloaded"] || record.GetDateTime("claimed_at").IsZero() {
		return fmt.Errorf("row %s claimed_at %v, pre-loaded row was %s", record.Id, record.GetDateTime("claimed_at"), w.loop().notes["preloaded"])
	}
	total, err := w.app.CountRecords("participants", dbx.HashExp{"session": w.loop().session.Id, "name_key": api.NameKey(name)})
	if err != nil || total != 1 {
		return fmt.Errorf("participants named %q: %d, %v", name, total, err)
	}
	return nil
}

func (w *world) joinWithNameAndEmail(code, name, email string) error {
	w.apiCall(http.MethodPost, "/api/am/join", "", defaultIP, map[string]string{"code": code, "name": name, "email": email, "device_name": "api"})
	return nil
}

func (w *world) joinWithNeither(code string) error {
	w.apiCall(http.MethodPost, "/api/am/join", "", defaultIP, map[string]string{"code": code, "device_name": "api"})
	return nil
}
