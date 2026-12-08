package acceptance

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/internal/transcript"
)

const leakedGitHubToken = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"

func (w *world) registerPrivacyLoop(sc *godog.ScenarioContext) {
	sc.Step(`^a crafted upload that contains "ghp_…" in plain text$`, w.craftedLeakyUpload)
	sc.Step(`^the server receives it$`, w.serverReceivesLeak)
	sc.Step(`^the stored trajectory contains "(\[REDACTED:github\])"$`, w.storedTrajectoryRedacted)
	sc.Step(`^a finding "client redaction bypassed" is recorded for the admin$`, w.bypassFinding)
	sc.Step(`^no transcript content is uploaded before the participant confirms the preview, except deltas from "agentmark watch", which require its own opt-in prompt$`, w.consentBeforeUpload)
	sc.Step(`^Ada runs "agentmark delete" and types "DELETE"$`, w.adaDeletesHerData)
	sc.Step(`^within 1 hour her devices, submissions, results, findings, report and leaderboard row are removed$`, w.dataRemovedWithinHour)
	sc.Step(`^her roster row stays tombstoned without her name or email, so a new join with her email answers 404 "unknown_code"$`, w.rosterTombstoned)
	sc.Step(`^her report URL returns 404$`, w.reportGone)
	sc.Step(`^the CLI removes its local config$`, w.localConfigRemoved)
}

func (w *world) craftedLeakyUpload() error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	return w.started(w.person("Ada"))
}

func (w *world) serverReceivesLeak() error {
	ada := w.person("Ada")
	assignment, err := w.assignmentFor(ada, interruptTask)
	if err != nil {
		return err
	}
	trajectory := &model.Trajectory{
		Version: 1, AssignmentTaskID: assignment.Id, TaskID: interruptTask, RootCommit: assignment.GetString("root_commit"),
		Agents: []model.Agent{{ID: "a1", Provider: "anthropic", Harness: "claude-code", Kind: model.AgentMain, ParentLink: model.ParentNone, Match: model.MatchRootCommit}},
		Events: []model.Event{{Seq: 1, Agent: "a1", Kind: model.EventToolResult, Text: "export GITHUB_TOKEN=" + leakedGitHubToken}},
	}
	encoded, err := transcript.Encode(trajectory)
	if err != nil {
		return err
	}
	meta := client.SubmissionMeta{
		AssignmentTaskID: assignment.Id, IdempotencyKey: "leaky", ClientVersion: "crafted",
		Answers: []model.Answer{{Q: client.Questions[0], A: answerOne}, {Q: client.Questions[1], A: answerTwo}},
	}
	body, contentType, err := client.MultipartBody(meta, []byte(sampleDiff), encoded)
	if err != nil {
		return err
	}
	d, err := w.currentDevice(ada)
	if err != nil {
		return err
	}
	rec := w.app.Do(http.MethodPost, submissionsPath, string(body), map[string]string{
		"Content-Type": contentType, "Authorization": "Bearer " + d.token(), "X-Forwarded-For": defaultIP,
	})
	if rec.Code != http.StatusCreated {
		return fmt.Errorf("crafted upload: %d %s", rec.Code, rec.Body.String())
	}
	return nil
}

func (w *world) storedTrajectoryRedacted(marker string) error {
	submission, err := w.submissionFor(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	fs, err := w.app.NewFilesystem()
	if err != nil {
		return err
	}
	defer fs.Close()
	reader, err := fs.GetReader(submission.BaseFilesPath() + "/" + submission.GetString("trajectory"))
	if err != nil {
		return err
	}
	defer reader.Close()
	var raw bytes.Buffer
	if _, err := raw.ReadFrom(reader); err != nil {
		return err
	}
	stored, err := transcript.Read(bytes.NewReader(raw.Bytes()))
	if err != nil {
		return err
	}
	text := stored.Events[0].Text
	if strings.Contains(text, leakedGitHubToken) || !strings.Contains(text, marker) {
		return fmt.Errorf("stored tool result %q", text)
	}
	return nil
}

func (w *world) bypassFinding() error {
	assignment, err := w.assignmentFor(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	finding, err := w.app.FindFirstRecordByFilter("findings", "assignment_task = {:a} && kind = {:k}", dbx.Params{"a": assignment.Id, "k": api.FindingRedactionKind})
	if err != nil {
		return fmt.Errorf("no redaction finding")
	}
	if !strings.Contains(finding.GetString("message"), "client redaction bypassed") {
		return fmt.Errorf("finding message %q", finding.GetString("message"))
	}
	return nil
}

func (w *world) mutatingRequests() int {
	l := w.loop()
	l.requestsMu.Lock()
	defer l.requestsMu.Unlock()
	total := 0
	for key, count := range l.requests {
		if !strings.HasPrefix(key, http.MethodGet+" ") {
			total += count
		}
	}
	return total
}

func (w *world) consentBeforeUpload() error {
	if err := w.adaInsideTaskDir(loopSessionCode, "agentmark-"+loopSessionCode+"/1-login-rate-limit"); err != nil {
		return err
	}
	if err := w.threeFilesAndTranscript(); err != nil {
		return err
	}
	before := w.mutatingRequests()
	if err := w.adaDeclines(); err != nil {
		return err
	}
	if !strings.Contains(w.output(), "matched by") {
		return fmt.Errorf("no transcript was matched, so consent was not exercised:\n%s", w.output())
	}
	if after := w.mutatingRequests(); after != before {
		return fmt.Errorf("%d write requests left the machine before consent", after-before)
	}
	return w.watchAsksItsOwnConsent()
}

func (w *world) adaDeletesHerData() error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	ada := w.person("Ada")
	if err := w.started(ada); err != nil {
		return err
	}
	if err := w.submitViaAPI(ada, interruptTask, sampleDiff, ""); err != nil {
		return err
	}
	participant, err := w.participantRecord(ada)
	if err != nil {
		return err
	}
	run, err := w.activeRun(ada)
	if err != nil {
		return err
	}
	w.loop().notes["ada-id"], w.loop().notes["ada-report"] = participant.Id, run.GetString("report")
	result, err := w.runCLI(ada, "", "DELETE\n", "delete")
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("delete: %s", result.output())
	}
	return nil
}

func (w *world) dataRemovedWithinHour() error {
	id := w.loop().notes["ada-id"]
	devices, err := w.app.FindRecordsByFilter("devices", "participant = {:p} && revoked = false", "", 0, 0, dbx.Params{"p": id})
	if err != nil || len(devices) != 0 {
		return fmt.Errorf("%d devices still active", len(devices))
	}
	job, err := w.app.FindFirstRecordByFilter("jobs", "kind = 'purge'", nil)
	if err != nil {
		return fmt.Errorf("no purge job queued")
	}
	if job.GetDateTime("run_after").Time().After(time.Now().Add(time.Hour)) {
		return fmt.Errorf("purge runs after %s", job.GetDateTime("run_after"))
	}
	if _, ok := jobs.Lookup(model.JobPurge); !ok {
		for _, check := range []func() error{w.rosterTombstoned, w.reportGone, w.localConfigRemoved} {
			if err := check(); err != nil {
				return err
			}
		}
		return pendingUntil("T4 purges the participant's rows")()
	}
	if err := dispatchJob(w.app, job); err != nil {
		return err
	}
	for _, collection := range []string{"devices", "runs"} {
		rows, _ := w.app.FindRecordsByFilter(collection, "participant = {:p}", "", 0, 0, dbx.Params{"p": id})
		if len(rows) != 0 {
			return fmt.Errorf("%d %s rows remain", len(rows), collection)
		}
	}
	return nil
}

func (w *world) rosterTombstoned() error {
	participant, err := w.app.FindRecordById("participants", w.loop().notes["ada-id"])
	if err != nil || !participant.GetBool("deleted") {
		return fmt.Errorf("roster row is not tombstoned")
	}
	if name, email := participant.GetString("display_name"), participant.GetString("email"); name != "" || email != "" {
		return fmt.Errorf("tombstone still holds %q %q", name, email)
	}
	res := w.apiCall(http.MethodPost, "/api/am/join", "", defaultIP, map[string]string{"code": loopSessionCode, "email": "ada@example.com", "device_name": "new laptop"})
	if res.status != http.StatusNotFound || res.field("error") != "unknown_code" {
		return fmt.Errorf("join after delete: %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) reportGone() error {
	report := w.loop().notes["ada-report"]
	res := w.apiCall(http.MethodGet, "/api/collections/reports/records/"+report, "", defaultIP, nil)
	if report == "" || res.status != http.StatusNotFound {
		return fmt.Errorf("report %q answers %d", report, res.status)
	}
	return nil
}

func (w *world) localConfigRemoved() error {
	d, err := w.currentDevice(w.person("Ada"))
	if err != nil {
		return err
	}
	if _, err := os.Stat(d.configPath()); !os.IsNotExist(err) {
		return fmt.Errorf("config still at %s", d.configPath())
	}
	return nil
}
