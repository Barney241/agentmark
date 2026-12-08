package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/guide"
)

func (w *world) registerGuide(sc *godog.ScenarioContext) {
	sc.Step(`^the session's tasks require "([^"]*)" and "([^"]*)"$`, w.tasksRequire)
	sc.Step(`^Ada's machine has go "([^"]*)" and node "([^"]*)"$`, w.adaMachineHas)
	sc.Step(`^(Ada|Bob) runs "agentmark doctor"$`, w.runsDoctor)
	sc.Step(`^it exits non-zero and lists "([^"]*)", "([^"]*)" and "([^"]*)"$`, w.exitsListing)
	sc.Step(`^it explains how to install Node\.js 24 on her system$`, w.explainsNodeInstall)
	sc.Step(`^it lists the transcript folders it found and mentions "([^"]*)"$`, w.listsTranscriptFolders)
	sc.Step(`^Bob has not joined and his machine has go "([^"]*)"$`, w.bobNotJoinedWithGo)
	sc.Step(`^it says "([^"]*)" and lists git, go, node and corepack$`, w.saysAndListsUsualTools)
	sc.Step(`^it exits non-zero$`, w.exitsNonZero)
	sc.Step(`^Bob joins the session$`, func() error { return w.bobJoins("bob@example.com") })
	sc.Step(`^the CLI tells him to run "agentmark doctor" now and "agentmark start" when the organizer says go$`, w.joinSaysNext)
	sc.Step(`^it warns "([^"]*)" with the fix and still creates the task dirs$`, w.warnsAndContinues)
	sc.Step(`^it prints "What to do now" with "cd" and the absolute session folder, each task folder and "agentmark submit"$`, w.printsStartGuide)
	sc.Step(`^"START_HERE\.md" in the session folder holds the same guide and is in no task's diff$`, w.startHereSaved)
	sc.Step(`^running "agentmark start" again succeeds and keeps "START_HERE\.md"$`, w.restartKeepsGuide)
	sc.Step(`^Ada ran "agentmark start" in "~/work"$`, w.adaStartsInWork)
	sc.Step(`^Ada runs "agentmark status" in her session folder$`, w.statusInSessionFolder)
	sc.Step(`^the last line starts with "([^"]*)" and names "([^"]*)"$`, w.lastLineNames)
	sc.Step(`^Ada runs "agentmark status" from a different folder$`, w.statusFromElsewhere)
	sc.Step(`^the last line names her first task folder by its full path$`, w.lastLineNamesFullTaskPath)
	sc.Step(`^anyone opens Ada's report$`, w.opensAdasReport)
	sc.Step(`^the page has a "What to do now" panel with how to work and hand in$`, w.reportHasPanel)
	sc.Step(`^her report's progress lists her 3 task folders as not submitted, with the deadline$`, w.progressListsTasks)
	sc.Step(`^once the session closes the progress is inactive, so the panel stays hidden$`, w.progressInactiveAfterClose)
	sc.Step(`^the CLI says to wait for the organizer to say go, then run "agentmark start" again$`, w.saysWaitForOrganizer)
}

func (w *world) tasksRequire(first, second string) error {
	for _, task := range defaultLoopTasks {
		record, err := w.app.FindFirstRecordByData("tasks", "task_id", task.id)
		if err != nil {
			return err
		}
		record.Set("requires", []string{first, second})
		if err := w.app.Save(record); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) fakeTools(versions map[string]string) error {
	bin := filepath.Join(w.root, "fake-tools")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	for tool, output := range versions {
		script := "#!/bin/sh\necho '" + output + "'\n"
		if err := os.WriteFile(filepath.Join(bin, tool), []byte(script), 0o755); err != nil {
			return err
		}
	}
	l := w.loop()
	l.extraEnv = append(l.extraEnv, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return nil
}

func (w *world) adaMachineHas(goVersion, nodeVersion string) error {
	return w.fakeTools(map[string]string{"go": "go version go" + goVersion + " linux/amd64", "node": "v" + nodeVersion})
}

func (w *world) runsDoctor(name string) error {
	_, err := w.runCLI(w.person(name), "", "", "doctor")
	return err
}

func (w *world) exitsNonZero() error {
	if result := w.loop().result; result.code == 0 {
		return fmt.Errorf("exit 0:\n%s", result.output())
	}
	return nil
}

func (w *world) exitsListing(first, second, third string) error {
	if err := w.exitsNonZero(); err != nil {
		return err
	}
	for _, line := range []string{first, second, third} {
		if err := w.cliPrints(line); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) explainsNodeInstall() error {
	out := w.loop().result.output()
	if !strings.Contains(out, "Node.js (24 or newer)") || !(strings.Contains(out, "brew install node@24") || strings.Contains(out, "fnm install 24") || strings.Contains(out, "nixpkgs#nodejs_24")) {
		return fmt.Errorf("no Node.js 24 fix in:\n%s", out)
	}
	return nil
}

func (w *world) listsTranscriptFolders(flag string) error {
	out := w.loop().result.output()
	if !strings.Contains(out, "logs      ") || !strings.Contains(out, flag) {
		return fmt.Errorf("no transcript folders line in:\n%s", out)
	}
	return nil
}

func (w *world) bobNotJoinedWithGo(goVersion string) error {
	if _, err := w.deviceOf(w.person("Bob"), "laptop"); err != nil {
		return err
	}
	return w.fakeTools(map[string]string{"go": "go version go" + goVersion + " linux/amd64"})
}

func (w *world) saysAndListsUsualTools(heading string) error {
	out := w.loop().result.output()
	if !strings.Contains(out, heading) {
		return fmt.Errorf("output lacks %q:\n%s", heading, out)
	}
	for _, tool := range []string{" git", " go ", " node", " corepack"} {
		if !strings.Contains(out, tool) {
			return fmt.Errorf("output lacks %q:\n%s", tool, out)
		}
	}
	return nil
}

func (w *world) joinSaysNext() error {
	out := w.loop().result.output()
	doctor := strings.Index(out, "`agentmark doctor`")
	start := strings.Index(out, "`agentmark start`")
	if doctor < 0 || start < doctor || !strings.Contains(out, "organizer to say go") {
		return fmt.Errorf("join output does not give the next steps:\n%s", out)
	}
	return nil
}

func (w *world) warnsAndContinues(warning string) error {
	result, err := w.runCLI(w.person("Ada"), "", "", "start")
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("start failed: %d %s", result.code, result.output())
	}
	for _, want := range []string{warning, "too old   node 20.11.0", "Node.js (24 or newer)", "Continuing anyway"} {
		if !strings.Contains(result.output(), want) {
			return fmt.Errorf("start output lacks %q:\n%s", want, result.output())
		}
	}
	return w.threeTaskDirs()
}

func (w *world) printsStartGuide() error {
	out := w.loop().result.output()
	dir, err := w.sessionDir(w.person("Ada"))
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	dirs, err := w.adaTaskDirs()
	if err != nil {
		return err
	}
	wants := []string{"What to do now", "cd " + abs, "`agentmark submit`"}
	for _, taskDir := range dirs {
		wants = append(wants, filepath.Base(taskDir))
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			return fmt.Errorf("start output lacks %q:\n%s", want, out)
		}
	}
	return nil
}

func (w *world) startHere() (string, error) {
	dir, err := w.sessionDir(w.person("Ada"))
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "START_HERE.md"))
	return string(raw), err
}

func (w *world) startHereSaved() error {
	guide, err := w.startHere()
	if err != nil {
		return err
	}
	dirs, err := w.adaTaskDirs()
	if err != nil {
		return err
	}
	for _, want := range []string{"# What to do now", "`agentmark submit`", "## Hand in each task"} {
		if !strings.Contains(guide, want) {
			return fmt.Errorf("START_HERE.md lacks %q:\n%s", want, guide)
		}
	}
	for _, dir := range dirs {
		if !strings.Contains(guide, filepath.Base(dir)) {
			return fmt.Errorf("START_HERE.md does not name %s", filepath.Base(dir))
		}
		root, err := gitOutput(dir, "rev-list", "--max-parents=0", "HEAD")
		if err != nil {
			return err
		}
		diff, err := client.BuildDiff(context.Background(), dir, root)
		if err != nil {
			return err
		}
		for _, file := range diff.Files {
			if strings.Contains(file.Path, "START_HERE") {
				return fmt.Errorf("%s diff includes %s", dir, file.Path)
			}
		}
	}
	return nil
}

func (w *world) restartKeepsGuide() error {
	result, err := w.runCLI(w.person("Ada"), "", "", "start")
	if err != nil {
		return err
	}
	if result.code != 0 || !strings.Contains(result.output(), "What to do now") {
		return fmt.Errorf("second start: %d %s", result.code, result.output())
	}
	_, err = w.startHere()
	return err
}

func (w *world) statusInSessionFolder() error {
	dir, err := w.sessionDir(w.person("Ada"))
	if err != nil {
		return err
	}
	_, err = w.runCLI(w.person("Ada"), dir, "", "status")
	return err
}

func (w *world) lastLineNames(prefix, folder string) error {
	result := w.loop().result
	lines := strings.Split(strings.TrimSpace(result.stdout), "\n")
	last := lines[len(lines)-1]
	if result.code != 0 || !strings.HasPrefix(last, prefix) || !strings.Contains(last, folder) {
		return fmt.Errorf("status exit %d, last line %q", result.code, last)
	}
	return nil
}

func (w *world) statusFromElsewhere() error {
	elsewhere := filepath.Join(w.root, "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		return err
	}
	_, err := w.runCLI(w.person("Ada"), elsewhere, "", "status")
	return err
}

func (w *world) lastLineNamesFullTaskPath() error {
	dir, err := w.taskDirOf(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	return w.lastLineNames("Next: open "+dir+" ", "1-login-rate-limit")
}

func (w *world) saysWaitForOrganizer() error {
	return w.cliFailsWith("wait for the organizer to say go, then run `agentmark start` again")
}

func (w *world) adaReportID() (string, error) {
	runs, err := w.runsOf(w.person("Ada"))
	if err != nil || len(runs) == 0 {
		return "", fmt.Errorf("Ada has no run: %v", err)
	}
	report, err := w.app.FindFirstRecordByData("reports", "run", runs[0].Id)
	if err != nil {
		return "", err
	}
	return report.Id, nil
}

func (w *world) publicGet(path string) (int, string, error) {
	res, err := http.Get(w.loop().url + path)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	return res.StatusCode, string(body), err
}

func (w *world) opensAdasReport() error {
	id, err := w.adaReportID()
	if err != nil {
		return err
	}
	status, body, err := w.publicGet("/r/" + id)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("GET /r/%s: %d", id, status)
	}
	w.loop().notes["report-page"] = body
	w.loop().notes["report-id"] = id
	return nil
}

func (w *world) reportHasPanel() error {
	body := w.loop().notes["report-page"]
	wants := []string{"data-next-panel", "What to do now", "agentmark-" + loopSessionCode + "/&lt;n&gt;-&lt;task&gt;", "<code>agentmark submit</code>"}
	if !strings.Contains(body, guide.Plain(guide.NoRemote)) {
		return fmt.Errorf("report panel lacks %q", guide.NoRemote)
	}
	for _, want := range wants {
		if !strings.Contains(body, want) {
			return fmt.Errorf("report page lacks %q", want)
		}
	}
	return nil
}

func (w *world) reportProgress() (api.Progress, error) {
	var progress api.Progress
	status, body, err := w.publicGet("/api/am/reports/" + w.loop().notes["report-id"] + "/progress")
	if err != nil {
		return progress, err
	}
	if status != http.StatusOK {
		return progress, fmt.Errorf("progress: %d %s", status, body)
	}
	return progress, json.Unmarshal([]byte(body), &progress)
}

func (w *world) progressListsTasks() error {
	progress, err := w.reportProgress()
	if err != nil {
		return err
	}
	if !progress.Active || progress.Deadline == nil || len(progress.Tasks) != 3 {
		return fmt.Errorf("progress %+v", progress)
	}
	dirs, err := w.adaTaskDirs()
	if err != nil {
		return err
	}
	for _, task := range progress.Tasks {
		if task.Submitted || filepath.Base(dirs[task.TaskID]) != task.Folder {
			return fmt.Errorf("task %+v does not match folder %s", task, dirs[task.TaskID])
		}
	}
	return nil
}

func (w *world) progressInactiveAfterClose() error {
	if err := w.sessionClosed(""); err != nil {
		return err
	}
	progress, err := w.reportProgress()
	if err != nil {
		return err
	}
	if progress.Active || len(progress.Tasks) != 0 {
		return fmt.Errorf("closed session progress %+v", progress)
	}
	return nil
}
