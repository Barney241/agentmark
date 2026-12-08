package acceptance

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/transcript"
	tt "github.com/Barney241/agentmark/internal/transcripttest"
)

const (
	sampleDiff = `diff --git a/handlers.go b/handlers.go
index 0000000..1111111 100644
--- a/handlers.go
+++ b/handlers.go
@@ -1 +1,2 @@
 package main
+var greeting = "hello"
`
	answerOne       = "It allows five login attempts per minute per IP and then answers 429."
	answerTwo       = "With a handler test that sends six requests and expects the last one to fail."
	submissionsPath = "/api/am/submissions"
	transcriptID    = "11111111-2222-3333-4444-555555555555"
)

var reportURLShape = regexp.MustCompile(`https://am\.example\.com/r/[A-Za-z0-9_-]+#`)

func answers(consent string) string {
	return answerOne + "\n" + answerTwo + "\n" + consent + "\n"
}

func (w *world) registerSubmission(sc *godog.ScenarioContext) {
	sc.Step(`^Ada started session "([^"]*)" and is inside "([^"]*)"$`, w.adaInsideTaskDir)
	sc.Step(`^she changed 3 files and Claude Code transcripts for this repo exist$`, w.threeFilesAndTranscript)
	sc.Step(`^Ada runs "agentmark submit"$`, w.adaRunsSubmit)
	sc.Step(`^the CLI computes the diff against the root commit, including uncommitted and untracked files, excluding TASK.md and .agentmark/$`, w.diffIncludesWork)
	sc.Step(`^it asks the 2 understanding questions and reads her answers$`, w.asksQuestions)
	sc.Step(`^it shows the preview: changed files with \+/- counts, matched transcripts \(provider, file, agents, turns, tokens, time range, match method\), redaction counts by kind, upload size$`, w.previewShown)
	sc.Step(`^it asks "([^"]*)"$`, w.cliPrints)
	sc.Step(`^she answers "y"$`, w.adaConsents)
	sc.Step(`^the upload returns 201$`, w.uploadCreated)
	sc.Step(`^the CLI prints "https://am.example.com/r/<slug>#([^"]*)"$`, w.reportURLPrinted)
	sc.Step(`^Ada runs "agentmark submit" and answers "n"$`, w.adaDeclines)
	sc.Step(`^no request is made to the submissions endpoint$`, w.noSubmissionRequest)
	sc.Step(`^the task stays "([^"]*)"$`, w.taskStays)
	sc.Step(`^Ada runs "agentmark submit --show"$`, w.adaRunsShow)
	sc.Step(`^the full redacted payload is written to "([^"]*)" and opened in \$PAGER before the prompt$`, w.payloadPaged)
	sc.Step(`^she runs "agentmark submit" again$`, w.adaRunsSubmit)
	sc.Step(`^the CLI says "already submitted" before computing anything$`, w.alreadySubmittedEarly)
	sc.Step(`^a crafted second upload for the same assignment gets 409 "already_submitted"$`, w.craftedSecondUpload)
	sc.Step(`^the submissions table has a unique index on assignment_task$`, w.uniqueSubmissionIndex)
	sc.Step(`^the upload succeeded but the response was lost$`, w.uploadResponseLost)
	sc.Step(`^the CLI retries with the same idempotency key$`, w.retrySameKey)
	sc.Step(`^the server returns 200 with the same submission id and report URL$`, w.sameSubmissionReturned)
	sc.Step(`^Ada's two linked devices submit "([^"]*)" at the same moment$`, w.concurrentSubmits)
	sc.Step(`^exactly one gets 201 and the other gets 409 "already_submitted"$`, w.oneWinner)
	sc.Step(`^her Claude Code transcripts live in "~/(\.claude-[a-z]+)" instead of "~/\.claude"$`, w.transcriptInProfile)
	sc.Step(`^the preview says it searched "~/(\.claude-[a-z]+)" and lists the transcript matched by "([^"]*)"$`, w.profileSearched)
	sc.Step(`^Ada is in "([^"]*)"$`, w.adaInSessionDir)
	sc.Step(`^she runs "agentmark submit"$`, w.adaRunsSubmit)
	sc.Step(`^the CLI lists unsubmitted tasks and asks which one$`, w.listsUnsubmitted)
	sc.Step(`^she runs "agentmark submit ([a-z0-9-]+)"$`, w.submitNamedTask)
	sc.Step(`^that task is submitted$`, w.namedTaskSubmitted)
	sc.Step(`^Ada works in a git worktree created from the task repo$`, w.adaWorktree)
	sc.Step(`^she runs "agentmark submit" there$`, w.submitInWorktree)
	sc.Step(`^the CLI resolves the task by root commit and diffs that worktree$`, w.worktreeSubmitted)
	sc.Step(`^Ada changed nothing$`, w.adaChangedNothing)
	sc.Step(`^the CLI warns "([^"]*)" and requires typing "submit empty"$`, w.emptyDiffGuard)
	sc.Step(`^Ada's deadline is (\d\d:\d\d:\d\d)$`, w.adaDeadlineIs)
	sc.Step(`^her upload arrives at (\d\d:\d\d:\d\d)$`, w.uploadArrivesAt)
	sc.Step(`^it is accepted \(120 s grace\)$`, w.uploadAccepted)
	sc.Step(`^an upload arrives at (\d\d:\d\d:\d\d)$`, w.lateUploadArrives)
	sc.Step(`^it gets 409 "deadline_passed" and the task stays "expired"$`, w.lateUploadRefused)
	sc.Step(`^Ada leaves an answer empty$`, w.emptyAnswer)
	sc.Step(`^the CLI asks again$`, w.questionAskedTwice)
	sc.Step(`^she types more than 600 characters$`, w.longAnswer)
	sc.Step(`^the answer is cut at 600 with a notice$`, w.answerCut)
	sc.Step(`^the redacted trajectory is larger than 20 MB gzip$`, w.hugeTrajectory)
	sc.Step(`^Ada submits$`, w.adaSubmitsYes)
	sc.Step(`^the CLI drops the largest tool results first, marks them truncated, and shows the reduced size in the preview$`, w.trajectoryShrunk)
	sc.Step(`^the server rejects anything above 25 MB with 413$`, w.serverRejectsHuge)
	sc.Step(`^Ada added a 40 MB binary file$`, w.addBinary)
	sc.Step(`^she submits$`, w.adaSubmitsYes)
	sc.Step(`^the binary is listed in the preview as "([^"]*)" and recorded in diff_stats$`, w.binaryListed)
	sc.Step(`^the file counts toward scope rules$`, w.binaryInPaths)
	sc.Step(`^no transcript matches the task$`, w.removeTranscript)
	sc.Step(`^the preview warns "([^"]*)"$`, w.cliPrints)
	sc.Step(`^she can pass "--transcripts <dir>" to add a location$`, w.extraTranscriptDir)
	sc.Step(`^Ada runs "agentmark submit --yes"$`, w.adaSubmitsYes)
	sc.Step(`^the preview is printed and the upload happens without a prompt$`, w.uploadWithoutPrompt)
	sc.Step(`^answers must be given via "--answer1" and "--answer2"$`, w.yesNeedsAnswers)
}

func (w *world) cwd() string { return w.loop().notes["cwd"] }

func (w *world) adaInsideTaskDir(code, rel string) error {
	if code != loopSessionCode {
		return fmt.Errorf("unexpected session %s", code)
	}
	if err := w.adaStarted(); err != nil {
		return err
	}
	work, err := w.workDir(w.person("Ada"))
	if err != nil {
		return err
	}
	dir := filepath.Join(work, filepath.FromSlash(rel))
	if _, err := os.Stat(filepath.Join(dir, ".agentmark", "task.json")); err != nil {
		return fmt.Errorf("%s is not a task dir: %v", rel, err)
	}
	w.loop().notes["cwd"] = dir
	return nil
}

func claudeRootOf(d *device) string { return filepath.Join(d.home, ".claude") }

func claudeSlugFor(dir string) string { return strings.NewReplacer("/", "-", ".", "-").Replace(dir) }

func (w *world) writeTranscript(root, cwd string) (string, error) {
	now := time.Now().UTC()
	path := tt.ClaudeMainPath(root, claudeSlugFor(cwd), transcriptID)
	builder := tt.NewClaude(transcriptID, cwd).
		User(now.Add(-3*time.Minute), "implement the login rate limit").
		Assistant(now.Add(-2*time.Minute), "msg-1", "claude-sonnet-5-5", tt.Usage(10, 100, 0, 1000, 20, "standard"), tt.Text("added the limiter"))
	return path, builder.Write(path)
}

func (w *world) threeFilesAndTranscript() error {
	dir := w.cwd()
	server := filepath.Join(dir, "server.go")
	raw, err := os.ReadFile(server)
	if err != nil {
		return err
	}
	edits := map[string]string{
		server:                             string(raw) + "\nfunc limitLogins(attempts int) bool { return attempts <= 5 }\n",
		filepath.Join(dir, "README.md"):    "# hello service\n\nLogins are limited to five attempts per minute.\n",
		filepath.Join(dir, "limiter.go"):   "package helloapi\n\nconst loginsPerMinute = 5\n",
		filepath.Join(dir, "TASK.md"):      "edited brief\n",
		filepath.Join(dir, ".agentmark/x"): "local state\n",
	}
	for path, content := range edits {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	d, err := w.currentDevice(w.person("Ada"))
	if err != nil {
		return err
	}
	path, err := w.writeTranscript(claudeRootOf(d), dir)
	w.loop().notes["transcript"] = path
	return err
}

func (w *world) submitIn(dir, stdin string, args ...string) (cliResult, error) {
	return w.runCLI(w.person("Ada"), dir, stdin, append([]string{"submit"}, args...)...)
}

func (w *world) adaRunsSubmit() error {
	_, err := w.submitIn(w.cwd(), answers(""))
	return err
}

func (w *world) output() string { return w.loop().result.output() }

func (w *world) diffIncludesWork() error {
	out := w.output()
	for _, want := range []string{"server.go  +", "README.md  +", "limiter.go  +"} {
		if !strings.Contains(out, want) {
			return fmt.Errorf("preview lacks %q:\n%s", want, out)
		}
	}
	for _, excluded := range []string{"TASK.md  +", ".agentmark/"} {
		if strings.Contains(out, excluded) {
			return fmt.Errorf("preview lists %q:\n%s", excluded, out)
		}
	}
	return nil
}

func (w *world) asksQuestions() error {
	for _, question := range client.Questions {
		if err := w.cliPrints(question); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) previewShown() error {
	out := w.output()
	transcriptLine := regexp.MustCompile(`claude \S+\.jsonl  agents 1, turns \d+, tokens \d+, \d\d:\d\d–\d\d:\d\d, matched by \S+`)
	if !transcriptLine.MatchString(out) {
		return fmt.Errorf("no transcript line in:\n%s", out)
	}
	for _, want := range []string{"Changed files:", "Redactions:", "Upload size: "} {
		if !strings.Contains(out, want) {
			return fmt.Errorf("preview lacks %q:\n%s", want, out)
		}
	}
	return nil
}

func (w *world) adaConsents() error {
	result, err := w.submitIn(w.cwd(), answers("y"))
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("submit: %s", result.output())
	}
	return nil
}

func (w *world) submissionFor(p *person, taskID string) (*core.Record, error) {
	assignment, err := w.assignmentFor(p, taskID)
	if err != nil {
		return nil, err
	}
	return w.app.FindFirstRecordByFilter("submissions", "assignment_task = {:a}", dbx.Params{"a": assignment.Id})
}

func (w *world) uploadCreated() error {
	if w.loop().requestCount(http.MethodPost+" "+submissionsPath) != 1 {
		return fmt.Errorf("%d uploads", w.loop().requestCount(http.MethodPost+" "+submissionsPath))
	}
	if _, err := w.submissionFor(w.person("Ada"), interruptTask); err != nil {
		return fmt.Errorf("no submission stored")
	}
	return w.cliPrints("Submitted. Your report:")
}

func (w *world) reportURLPrinted(taskID string) error {
	out := w.output()
	match := reportURLShape.FindStringIndex(out)
	if match == nil || !strings.HasPrefix(out[match[1]:], taskID) {
		return fmt.Errorf("no report URL for %s in:\n%s", taskID, out)
	}
	return nil
}

func (w *world) adaDeclines() error {
	result, err := w.submitIn(w.cwd(), answers("n"))
	if err != nil {
		return err
	}
	if !strings.Contains(result.output(), "Nothing uploaded.") {
		return fmt.Errorf("decline: %s", result.output())
	}
	return nil
}

func (w *world) noSubmissionRequest() error {
	if count := w.loop().requestCount(http.MethodPost + " " + submissionsPath); count != 0 {
		return fmt.Errorf("%d requests reached the submissions endpoint", count)
	}
	return nil
}

func (w *world) taskStays(status string) error {
	assignment, err := w.assignmentFor(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	if assignment.GetString("status") != status {
		return fmt.Errorf("status %q", assignment.GetString("status"))
	}
	return nil
}

func (w *world) adaRunsShow() error {
	w.loop().extraEnv = []string{"PAGER=cat"}
	_, err := w.submitIn(w.cwd(), answers("n"), "--show")
	return err
}

func (w *world) payloadPaged(rel string) error {
	path := filepath.Join(w.cwd(), filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("preview file is not JSON: %v", err)
	}
	out := w.output()
	paged := strings.Index(out, strings.TrimSpace(string(raw))[:40])
	prompt := strings.Index(out, client.ConsentPrompt)
	if paged < 0 || prompt < 0 || paged > prompt {
		return fmt.Errorf("pager output at %d, prompt at %d", paged, prompt)
	}
	return nil
}

func (w *world) alreadySubmittedEarly() error {
	if err := w.cliFailsWith("already submitted"); err != nil {
		return err
	}
	out := w.output()
	for _, computed := range []string{"Changed files:", client.Questions[0], client.ConsentPrompt} {
		if strings.Contains(out, computed) {
			return fmt.Errorf("the CLI computed %q first", computed)
		}
	}
	return nil
}

func (w *world) craftedSecondUpload() error {
	res, err := w.uploadViaAPI(w.person("Ada"), interruptTask, sampleDiff, "another-key")
	if err != nil {
		return err
	}
	if res.status != http.StatusConflict || res.field("error") != "already_submitted" {
		return fmt.Errorf("second upload: %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) uniqueSubmissionIndex() error {
	collection, err := w.app.FindCollectionByNameOrId("submissions")
	if err != nil {
		return err
	}
	for _, index := range collection.Indexes {
		if strings.Contains(strings.ToUpper(index), "UNIQUE") && strings.Contains(index, "assignment_task") {
			return nil
		}
	}
	return fmt.Errorf("no unique index on assignment_task: %v", collection.Indexes)
}

func (w *world) uploadResponseLost() error {
	res, err := w.uploadViaAPI(w.person("Ada"), interruptTask, sampleDiff, "retry-key")
	if err != nil {
		return err
	}
	if res.status != http.StatusCreated {
		return fmt.Errorf("first upload: %d %s", res.status, res.body)
	}
	w.loop().notes["first-upload"] = res.body
	return nil
}

func (w *world) retrySameKey() error {
	_, err := w.uploadViaAPI(w.person("Ada"), interruptTask, sampleDiff, "retry-key")
	return err
}

func (w *world) sameSubmissionReturned() error {
	res := w.loop().response
	var first, again client.SubmissionResult
	if err := jsonUnmarshal(w.loop().notes["first-upload"], &first); err != nil {
		return err
	}
	if err := jsonUnmarshal(res.body, &again); err != nil || res.status != http.StatusOK {
		return fmt.Errorf("retry: %d %s", res.status, res.body)
	}
	if first.SubmissionID == "" || first != again {
		return fmt.Errorf("first %+v, retry %+v", first, again)
	}
	return nil
}

func (w *world) concurrentSubmits(taskID string) error {
	ada := w.person("Ada")
	laptop, err := w.currentDevice(ada)
	if err != nil {
		return err
	}
	if err := w.linkSecondDevice(ada, "desktop"); err != nil {
		return err
	}
	desktop := ada.current
	results := make([]apiResult, 2)
	var wg sync.WaitGroup
	for i, d := range []*device{laptop, desktop} {
		wg.Go(func() {
			results[i] = w.uploadWithToken(ada, d.token(), taskID, fmt.Sprintf("device-%d", i))
		})
	}
	wg.Wait()
	w.loop().notes["concurrent"] = fmt.Sprintf("%d %s|%d %s", results[0].status, results[0].field("error"), results[1].status, results[1].field("error"))
	return nil
}

func (w *world) oneWinner() error {
	got := w.loop().notes["concurrent"]
	if got != "201 |409 already_submitted" && got != "409 already_submitted|201 " {
		return fmt.Errorf("concurrent results %s", got)
	}
	return nil
}

func (w *world) adaInSessionDir(rel string) error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	if err := w.started(w.person("Ada")); err != nil {
		return err
	}
	work, err := w.workDir(w.person("Ada"))
	if err != nil {
		return err
	}
	w.loop().notes["cwd"] = filepath.Join(work, rel)
	return nil
}

func (w *world) listsUnsubmitted() error {
	if err := w.cliPrints("Unsubmitted tasks:"); err != nil {
		return err
	}
	for _, task := range defaultLoopTasks {
		if err := w.cliPrints(task.id); err != nil {
			return err
		}
	}
	return w.cliPrints("Which task?")
}

func (w *world) submitNamedTask(taskID string) error {
	w.loop().notes["named-task"] = taskID
	result, err := w.submitIn(w.cwd(), "submit empty\n"+answers("y"), taskID)
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("submit %s: %s", taskID, result.output())
	}
	return nil
}

func (w *world) namedTaskSubmitted() error {
	if _, err := w.submissionFor(w.person("Ada"), w.loop().notes["named-task"]); err != nil {
		return fmt.Errorf("%s was not submitted", w.loop().notes["named-task"])
	}
	return nil
}

func gitIn(dir string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %v: %v %s", args, err, out)
	}
	return nil
}

func (w *world) adaWorktree() error {
	tree := filepath.Join(filepath.Dir(w.cwd()), "wt-login")
	if err := gitIn(w.cwd(), "worktree", "add", "-q", "-b", "fix", tree); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tree, "worktree_only.go"), []byte("package helloapi\n\nconst fromWorktree = true\n"), 0o644); err != nil {
		return err
	}
	w.loop().notes["worktree"] = tree
	return nil
}

func (w *world) submitInWorktree() error {
	result, err := w.submitIn(w.loop().notes["worktree"], answers("y"))
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("submit in worktree: %s", result.output())
	}
	return nil
}

func (w *world) storedDiff(submission *core.Record) (string, error) {
	fs, err := w.app.NewFilesystem()
	if err != nil {
		return "", err
	}
	defer fs.Close()
	reader, err := fs.GetReader(submission.BaseFilesPath() + "/" + submission.GetString("diff"))
	if err != nil {
		return "", err
	}
	defer reader.Close()
	var buffer bytes.Buffer
	_, err = buffer.ReadFrom(reader)
	return buffer.String(), err
}

func (w *world) worktreeSubmitted() error {
	submission, err := w.submissionFor(w.person("Ada"), interruptTask)
	if err != nil {
		return fmt.Errorf("no submission for %s", interruptTask)
	}
	diff, err := w.storedDiff(submission)
	if err != nil {
		return err
	}
	if !strings.Contains(diff, "worktree_only.go") || strings.Contains(diff, "limiter.go") {
		return fmt.Errorf("stored diff is not the worktree's:\n%s", diff)
	}
	return nil
}

func (w *world) adaChangedNothing() error {
	if err := gitIn(w.cwd(), "checkout", "-q", "--", "."); err != nil {
		return err
	}
	return gitIn(w.cwd(), "clean", "-qfd", "-e", ".agentmark")
}

func (w *world) emptyDiffGuard(warning string) error {
	if err := w.cliPrints(warning); err != nil {
		return err
	}
	if err := w.cliFailsWith("nothing uploaded"); err != nil {
		return err
	}
	result, err := w.submitIn(w.cwd(), "submit empty\n"+answers("n"))
	if err != nil {
		return err
	}
	if !strings.Contains(result.output(), client.Questions[0]) {
		return fmt.Errorf("typing submit empty did not continue:\n%s", result.output())
	}
	return nil
}

func (w *world) adaDeadlineIs(clock string) error {
	deadline, err := today(clock)
	if err != nil {
		return err
	}
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	run.Set("started_at", deadline.Add(-time.Duration(run.GetInt("time_box_min"))*time.Minute))
	if run.GetInt("time_box_min") == 0 {
		run.Set("started_at", deadline.Add(-75*time.Minute))
	}
	if err := w.app.Save(run); err != nil {
		return err
	}
	session, err := w.refreshSession()
	if err != nil {
		return err
	}
	if err := api.RecomputeDeadlines(w.app, session); err != nil {
		return err
	}
	run, _ = w.activeRun(w.person("Ada"))
	if got := run.GetDateTime("deadline").Time().UTC().Format(clockLayout); got != clock {
		return fmt.Errorf("deadline %s", got)
	}
	return nil
}

func (w *world) uploadAt(clock, taskID string) error {
	at, err := today(clock)
	if err != nil {
		return err
	}
	w.setClock(at)
	if err := w.dispatchDue(string(model.JobExpire)); err != nil {
		return err
	}
	_, err = w.uploadViaAPI(w.person("Ada"), taskID, sampleDiff, "")
	return err
}

func (w *world) uploadArrivesAt(clock string) error { return w.uploadAt(clock, interruptTask) }

func (w *world) uploadAccepted() error {
	if res := w.loop().response; res.status != http.StatusCreated {
		return fmt.Errorf("upload in grace: %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) lateUploadArrives(clock string) error { return w.uploadAt(clock, "table-a11y") }

func (w *world) lateUploadRefused() error {
	res := w.loop().response
	if res.status != http.StatusConflict || res.field("error") != "deadline_passed" {
		return fmt.Errorf("late upload: %d %s", res.status, res.body)
	}
	assignment, err := w.assignmentFor(w.person("Ada"), "table-a11y")
	if err != nil {
		return err
	}
	if assignment.GetString("status") != "expired" {
		return fmt.Errorf("status %q", assignment.GetString("status"))
	}
	return nil
}

func (w *world) emptyAnswer() error {
	_, err := w.submitIn(w.cwd(), "\n"+answers("n"))
	return err
}

func (w *world) questionAskedTwice() error {
	out := w.output()
	if strings.Count(out, "> ") < 3 || !strings.Contains(out, "an answer is required") {
		return fmt.Errorf("the empty answer was not asked again:\n%s", out)
	}
	return nil
}

func (w *world) longAnswer() error {
	w.loop().extraEnv = []string{"PAGER=true"}
	long := strings.Repeat("rate limit ", 70)
	_, err := w.submitIn(w.cwd(), long+"\n"+answerTwo+"\nn\n", "--show")
	return err
}

func (w *world) answerCut() error {
	if err := w.cliPrints("answer 1 cut at 600 characters"); err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(w.cwd(), ".agentmark", "upload-preview.json"))
	if err != nil {
		return err
	}
	var preview struct {
		Meta client.SubmissionMeta `json:"meta"`
	}
	if err := json.Unmarshal(raw, &preview); err != nil {
		return err
	}
	if len(preview.Meta.Answers) == 0 || len([]rune(preview.Meta.Answers[0].A)) != 600 {
		return fmt.Errorf("answers %+v", preview.Meta.Answers)
	}
	return nil
}

func randomText(n int) string {
	raw := make([]byte, n*3/4)
	_, _ = rand.Read(raw)
	return base64.StdEncoding.EncodeToString(raw)
}

func (w *world) hugeTrajectory() error {
	trajectory := &model.Trajectory{Version: 1, TaskID: interruptTask}
	for i := range 7000 {
		size := 4 << 10
		if i%1000 == 0 {
			size = 64 << 10
		}
		trajectory.Events = append(trajectory.Events, model.Event{Seq: int64(i), Agent: "a1", Kind: model.EventToolResult, Text: randomText(size)})
	}
	raw, err := json.Marshal(trajectory)
	if err != nil {
		return err
	}
	if len(raw) < transcript.MaxTrajectoryGzipBytes {
		return fmt.Errorf("fixture trajectory is only %d bytes", len(raw))
	}
	encoded, err := transcript.Encode(trajectory)
	if err != nil {
		return err
	}
	w.loop().notes["shrunk-size"] = fmt.Sprint(len(encoded))
	w.loop().notes["largest-text"] = trajectory.Events[0].Text
	return nil
}

func (w *world) trajectoryShrunk() error {
	size := w.loop().notes["shrunk-size"]
	var encoded int
	if _, err := fmt.Sscan(size, &encoded); err != nil || encoded > transcript.MaxTrajectoryGzipBytes {
		return fmt.Errorf("encoded size %s", size)
	}
	if largest := w.loop().notes["largest-text"]; len(largest) > 4<<10 || !strings.Contains(largest, "truncated") {
		return fmt.Errorf("the largest tool result was not truncated and marked (%d bytes)", len(largest))
	}
	var preview bytes.Buffer
	client.Payload{Size: encoded}.WritePreview(&preview)
	if !strings.Contains(preview.String(), "Upload size: ") {
		return fmt.Errorf("preview has no size:\n%s", preview.String())
	}
	return nil
}

func (w *world) serverRejectsHuge() error {
	ada := w.person("Ada")
	d, err := w.currentDevice(ada)
	if err != nil {
		return err
	}
	assignment, err := w.assignmentFor(ada, interruptTask)
	if err != nil {
		return err
	}
	meta := client.SubmissionMeta{AssignmentTaskID: assignment.Id, IdempotencyKey: "huge"}
	body, contentType, err := client.MultipartBody(meta, []byte(strings.Repeat("+x\n", 9<<20)), []byte("gz"))
	if err != nil {
		return err
	}
	rec := w.app.Do(http.MethodPost, submissionsPath, string(body), map[string]string{
		"Content-Type": contentType, "Authorization": "Bearer " + d.token(), "X-Forwarded-For": defaultIP,
	})
	if rec.Code != http.StatusRequestEntityTooLarge {
		return fmt.Errorf("26 MB upload: %d %s", rec.Code, rec.Body.String())
	}
	return nil
}

func (w *world) addBinary() error {
	file, err := os.Create(filepath.Join(w.cwd(), "assets.bin"))
	if err != nil {
		return err
	}
	defer file.Close()
	return file.Truncate(40 << 20)
}

func (w *world) adaSubmitsYes() error {
	_, err := w.submitIn(w.cwd(), "", "--yes", "--answer1", answerOne, "--answer2", answerTwo)
	return err
}

func (w *world) storedStats() (model.DiffStats, error) {
	var stats model.DiffStats
	submission, err := w.submissionFor(w.person("Ada"), interruptTask)
	if err != nil {
		return stats, fmt.Errorf("no submission: %s", w.output())
	}
	err = submission.UnmarshalJSONField("diff_stats", &stats)
	return stats, err
}

func (w *world) binaryListed(note string) error {
	if err := w.cliPrints("assets.bin  (" + note + ")"); err != nil {
		return err
	}
	stats, err := w.storedStats()
	if err != nil {
		return err
	}
	for _, path := range stats.Paths {
		if path == "assets.bin" {
			return nil
		}
	}
	return fmt.Errorf("diff_stats.paths %v", stats.Paths)
}

func (w *world) binaryInPaths() error {
	submission, err := w.submissionFor(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	diff, err := w.storedDiff(submission)
	if err != nil {
		return err
	}
	if strings.Contains(diff, "assets.bin") {
		return fmt.Errorf("binary content reached the diff")
	}
	stats, _ := w.storedStats()
	if stats.Files < 4 {
		return fmt.Errorf("diff_stats.files %d does not count the binary", stats.Files)
	}
	return nil
}

func (w *world) removeTranscript() error {
	return os.Remove(w.loop().notes["transcript"])
}

func (w *world) transcriptInProfile(profile string) error {
	d, err := w.currentDevice(w.person("Ada"))
	if err != nil {
		return err
	}
	old := w.loop().notes["transcript"]
	rel, err := filepath.Rel(claudeRootOf(d), old)
	if err != nil {
		return err
	}
	moved := filepath.Join(d.home, profile, rel)
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		return err
	}
	if err := os.Rename(old, moved); err != nil {
		return err
	}
	w.loop().notes["transcript"] = moved
	return nil
}

func (w *world) profileSearched(profile, method string) error {
	out := w.output()
	searched := regexp.MustCompile(`(?m)^  searched .*~/` + regexp.QuoteMeta(profile) + `(,|$)`)
	if !searched.MatchString(out) {
		return fmt.Errorf("preview does not list ~/%s as searched:\n%s", profile, out)
	}
	if !strings.Contains(out, transcriptID+".jsonl") || !strings.Contains(out, "matched by "+method) {
		return fmt.Errorf("transcript in ~/%s not matched by %s:\n%s", profile, method, out)
	}
	return nil
}

func (w *world) extraTranscriptDir() error {
	if err := w.cliPrints("--transcripts <dir>"); err != nil {
		return err
	}
	other, err := w.taskDirOf(w.person("Ada"), "table-a11y")
	if err != nil {
		return err
	}
	extra := filepath.Join(w.root, "elsewhere", ".claude")
	if _, err := w.writeTranscript(extra, other); err != nil {
		return err
	}
	result, err := w.submitIn(other, "submit empty\n"+answers("n"), "--transcripts", extra)
	if err != nil {
		return err
	}
	if !strings.Contains(result.output(), transcriptID+".jsonl") {
		return fmt.Errorf("extra transcript dir not used:\n%s", result.output())
	}
	return nil
}

func (w *world) uploadWithoutPrompt() error {
	if strings.Contains(w.output(), client.ConsentPrompt) {
		return fmt.Errorf("prompted with --yes")
	}
	if err := w.cliPrints("Upload size: "); err != nil {
		return err
	}
	if _, err := w.submissionFor(w.person("Ada"), interruptTask); err != nil {
		return fmt.Errorf("nothing uploaded: %s", w.output())
	}
	return nil
}

func (w *world) yesNeedsAnswers() error {
	other, err := w.taskDirOf(w.person("Ada"), "table-a11y")
	if err != nil {
		return err
	}
	if _, err := w.submitIn(other, "", "--yes"); err != nil {
		return err
	}
	return w.cliFailsWith("--yes needs both --answer1 and --answer2")
}

func (w *world) uploadWithToken(p *person, token, taskID, key string) apiResult {
	body, contentType, err := w.uploadBody(p, taskID, sampleDiff, key)
	if err != nil {
		return apiResult{status: -1, body: err.Error()}
	}
	rec := w.app.Do(http.MethodPost, submissionsPath, string(body), map[string]string{
		"Content-Type": contentType, "Authorization": "Bearer " + token, "X-Forwarded-For": defaultIP,
	})
	return responseOf(rec)
}

func (w *world) uploadBody(p *person, taskID, diff, key string) ([]byte, string, error) {
	assignment, err := w.assignmentFor(p, taskID)
	if err != nil {
		return nil, "", err
	}
	if key == "" {
		key = "key-" + assignment.Id
	}
	trajectory, err := transcript.Encode(&model.Trajectory{Version: 1, AssignmentTaskID: assignment.Id, TaskID: taskID, RootCommit: assignment.GetString("root_commit")})
	if err != nil {
		return nil, "", err
	}
	meta := client.SubmissionMeta{
		AssignmentTaskID: assignment.Id,
		IdempotencyKey:   key,
		ClientVersion:    "acceptance",
		Answers:          []model.Answer{{Q: client.Questions[0], A: answerOne}, {Q: client.Questions[1], A: answerTwo}},
		DiffStats:        model.DiffStats{Files: 1, Added: 1, Paths: []string{"handlers.go"}},
	}
	return client.MultipartBody(meta, []byte(diff), trajectory)
}

func (w *world) uploadViaAPI(p *person, taskID, diff, key string) (apiResult, error) {
	body, contentType, err := w.uploadBody(p, taskID, diff, key)
	if err != nil {
		return apiResult{}, err
	}
	d, err := w.currentDevice(p)
	if err != nil {
		return apiResult{}, err
	}
	rec := w.app.Do(http.MethodPost, submissionsPath, string(body), map[string]string{
		"Content-Type": contentType, "Authorization": "Bearer " + d.token(), "X-Forwarded-For": defaultIP,
	})
	l := w.loop()
	l.previous, l.response = l.response, responseOf(rec)
	return l.response, nil
}

func (w *world) submitViaAPI(p *person, taskID, diff, key string) error {
	res, err := w.uploadViaAPI(p, taskID, diff, key)
	if err != nil {
		return err
	}
	if res.status != http.StatusCreated {
		return fmt.Errorf("submit %s: %d %s", taskID, res.status, res.body)
	}
	return nil
}
