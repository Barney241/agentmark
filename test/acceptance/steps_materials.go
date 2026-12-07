package acceptance

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/client"
)

const ossTask = "slow-reports"

func (w *world) registerMaterials(sc *godog.ScenarioContext) {
	sc.Step(`^Ada is joined to open session "([^"]*)" with (\d+) tasks$`, w.adaJoinedWithTasks)
	sc.Step(`^Ada runs "agentmark start" in "~/work"$`, w.adaStartsInWork)
	sc.Step(`^"~/work/agentmark-BRNO-7K2Q/1-login-rate-limit" and two more task dirs exist$`, w.threeTaskDirs)
	sc.Step(`^each is a git repo with exactly one commit$`, w.oneCommitEach)
	sc.Step(`^that commit equals the root_commit the server returned for the assignment$`, w.rootsMatchServer)
	sc.Step(`^Ada and Bob both got "([^"]*)"$`, w.adaAndBobGot)
	sc.Step(`^their root commits differ$`, w.rootsDiffer)
	sc.Step(`^the database enforces unique\(root_commit\)$`, w.uniqueRootIndex)
	sc.Step(`^Ada opens TASK.md$`, w.adaOpensTaskMD)
	sc.Step(`^it contains the brief text, a "Task token: amt_" line, the MCP URL "/mcp" with a bearer token and its tool names$`, w.taskMDFooter)
	sc.Step(`^it contains no hint of hidden tests, solution or rubric$`, w.taskMDHidesSecrets)
	sc.Step(`^Ada reads ".agentmark/task.json" and TASK.md$`, w.adaOpensTaskMD)
	sc.Step(`^neither contains the root commit SHA or the deadline$`, w.noRootOrDeadline)
	sc.Step(`^the CLI gets the root from "git rev-list --max-parents=0 HEAD" and the deadline from "/api/am/status"$`, w.rootFromGitDeadlineFromStatus)
	sc.Step(`^Ada deleted "([^"]*)"$`, w.adaDeletedDir)
	sc.Step(`^she runs "agentmark start"$`, w.adaReruns)
	sc.Step(`^"([^"]*)" is re-cloned with the same root commit$`, w.recloned)
	sc.Step(`^the other dirs are untouched$`, w.othersUntouched)
	sc.Step(`^"([^"]*)" exists but is an unrelated repo$`, w.foreignRepo)
	sc.Step(`^the CLI leaves it untouched and prints "([^"]*)"$`, w.foreignUntouched)
	sc.Step(`^Bob requests the bundle URL of Ada's assignment with his device token$`, w.bobRequestsAdaBundle)
	sc.Step(`^he gets 404$`, w.bobGets404)
	sc.Step(`^Ada runs "agentmark mcp" inside a task dir$`, w.adaRunsMCP)
	sc.Step(`^it prints ready-to-paste config for Claude Code, Codex and Cursor with the task's MCP URL and token$`, w.mcpSnippets)
	sc.Step(`^"([^"]*)" is based on an MIT repo pinned at a commit$`, w.ossBasedTask)
	sc.Step(`^its task dir contains the upstream LICENSE unchanged$`, w.licenseUnchanged)
	sc.Step(`^TASK.md lists "([^"]*)" under protected files with "([^"]*)"$`, w.taskMDProtected)
	sc.Step(`^"agentmark status" lists "([^"]*)" with the same note$`, w.statusProtected)
}

func (w *world) adaJoinedWithTasks(code string, n int) error {
	if code != loopSessionCode || n != len(defaultLoopTasks) {
		return fmt.Errorf("unexpected session %s with %d tasks", code, n)
	}
	if err := w.ensureSession(); err != nil {
		return err
	}
	return w.joined(w.person("Ada"))
}

func (w *world) adaStartsInWork() error { return w.started(w.person("Ada")) }

func (w *world) adaTaskDirs() (map[string]string, error) {
	dirs := map[string]string{}
	for _, task := range defaultLoopTasks {
		dir, err := w.taskDirOf(w.person("Ada"), task.id)
		if err != nil {
			return nil, err
		}
		dirs[task.id] = dir
	}
	return dirs, nil
}

func (w *world) threeTaskDirs() error {
	dirs, err := w.adaTaskDirs()
	if err != nil {
		return err
	}
	if filepath.Base(dirs[interruptTask]) != "1-login-rate-limit" {
		return fmt.Errorf("first task dir is %s", dirs[interruptTask])
	}
	for _, dir := range dirs {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			return fmt.Errorf("%s is not a repo", dir)
		}
	}
	return nil
}

func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func (w *world) oneCommitEach() error {
	dirs, err := w.adaTaskDirs()
	if err != nil {
		return err
	}
	for id, dir := range dirs {
		count, err := gitOutput(dir, "rev-list", "--count", "HEAD")
		if err != nil || count != "1" {
			return fmt.Errorf("%s has %s commits (%v)", id, count, err)
		}
	}
	return nil
}

func (w *world) rootsMatchServer() error {
	dirs, err := w.adaTaskDirs()
	if err != nil {
		return err
	}
	for id, dir := range dirs {
		root, err := gitOutput(dir, "rev-list", "--max-parents=0", "HEAD")
		if err != nil {
			return err
		}
		assignment, err := w.assignmentFor(w.person("Ada"), id)
		if err != nil {
			return err
		}
		if root != assignment.GetString("root_commit") {
			return fmt.Errorf("%s root %s, server %s", id, root, assignment.GetString("root_commit"))
		}
	}
	return nil
}

func (w *world) adaAndBobGot(taskID string) error {
	for _, first := range []string{"Ada", "Bob"} {
		if err := w.started(w.person(first)); err != nil {
			return err
		}
		if _, err := w.assignmentFor(w.person(first), taskID); err != nil {
			return fmt.Errorf("%s did not get %s", first, taskID)
		}
	}
	w.loop().notes["shared-task"] = taskID
	return nil
}

func (w *world) rootsDiffer() error {
	taskID := w.loop().notes["shared-task"]
	ada, err := w.assignmentFor(w.person("Ada"), taskID)
	if err != nil {
		return err
	}
	bob, err := w.assignmentFor(w.person("Bob"), taskID)
	if err != nil {
		return err
	}
	if ada.GetString("root_commit") == "" || ada.GetString("root_commit") == bob.GetString("root_commit") {
		return fmt.Errorf("roots %q and %q", ada.GetString("root_commit"), bob.GetString("root_commit"))
	}
	return nil
}

func (w *world) uniqueRootIndex() error {
	collection, err := w.app.FindCollectionByNameOrId("assignment_tasks")
	if err != nil {
		return err
	}
	for _, index := range collection.Indexes {
		if strings.Contains(strings.ToUpper(index), "UNIQUE") && strings.Contains(index, "root_commit") {
			ada, _ := w.assignmentFor(w.person("Ada"), w.loop().notes["shared-task"])
			bob, _ := w.assignmentFor(w.person("Bob"), w.loop().notes["shared-task"])
			bob.Set("root_commit", ada.GetString("root_commit"))
			if err := w.app.Save(bob); err == nil {
				return fmt.Errorf("a duplicate root_commit was saved")
			}
			return nil
		}
	}
	return fmt.Errorf("no unique root_commit index: %v", collection.Indexes)
}

func (w *world) adaOpensTaskMD() error {
	if err := w.started(w.person("Ada")); err != nil {
		return err
	}
	dir, err := w.taskDirOf(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	w.loop().notes["cwd"] = dir
	return nil
}

func (w *world) readTaskFile(rel string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(w.cwd(), filepath.FromSlash(rel)))
	return string(raw), err
}

func (w *world) taskMDFooter() error {
	text, err := w.readTaskFile("TASK.md")
	if err != nil {
		return err
	}
	brief, err := os.ReadFile(filepath.Join(w.taskDir(interruptTask), "brief.md"))
	if err != nil {
		return err
	}
	firstLine := strings.SplitN(strings.TrimSpace(string(brief)), "\n", 2)[0]
	for _, want := range []string{firstLine, "Task token: amt_", loopPublicURL + "/mcp", "Authorization: Bearer amm_", "tracker_get_ticket"} {
		if !strings.Contains(text, want) {
			return fmt.Errorf("TASK.md lacks %q:\n%s", want, text)
		}
	}
	return nil
}

func (w *world) taskMDHidesSecrets() error {
	text, err := w.readTaskFile("TASK.md")
	if err != nil {
		return err
	}
	rubric, _ := os.ReadFile(filepath.Join(w.taskDir(interruptTask), "rubric.md"))
	solution, _ := os.ReadFile(filepath.Join(w.taskDir(interruptTask), "solution.patch"))
	forbidden := []string{"hidden/", "TestGreetByName", "TestGreetTrimsName", "solution.patch", "rubric"}
	for _, line := range strings.Split(string(rubric)+string(solution), "\n") {
		if line = strings.TrimSpace(strings.TrimLeft(line, "+-# ")); len(line) > 30 {
			forbidden = append(forbidden, line)
		}
	}
	for _, leak := range forbidden {
		if strings.Contains(text, leak) {
			return fmt.Errorf("TASK.md leaks %q", leak)
		}
	}
	return nil
}

func (w *world) noRootOrDeadline() error {
	assignment, err := w.assignmentFor(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	deadline := run.GetDateTime("deadline").Time().UTC()
	leaks := []string{assignment.GetString("root_commit"), assignment.GetString("root_commit")[:12], deadline.Format("15:04:05"), deadline.Format("2006-01-02T15:04")}
	for _, rel := range []string{".agentmark/task.json", "TASK.md"} {
		committed, err := gitOutput(w.cwd(), "show", "HEAD:"+rel)
		if err != nil {
			return fmt.Errorf("%s is not committed: %v", rel, err)
		}
		local, err := w.readTaskFile(rel)
		if err != nil {
			return err
		}
		for _, leak := range leaks {
			if strings.Contains(committed, leak) || strings.Contains(local, leak) {
				return fmt.Errorf("%s contains %q", rel, leak)
			}
		}
	}
	return nil
}

func (w *world) rootFromGitDeadlineFromStatus() error {
	local, found := client.FindLocalTask(context.Background(), w.cwd())
	if !found {
		return fmt.Errorf("the CLI does not recognise %s as a task dir", w.cwd())
	}
	assignment, _ := w.assignmentFor(w.person("Ada"), interruptTask)
	if local.Root != assignment.GetString("root_commit") {
		return fmt.Errorf("local root %s", local.Root)
	}
	result, err := w.runCLI(w.person("Ada"), w.cwd(), "", "status")
	if err != nil {
		return err
	}
	run, _ := w.activeRun(w.person("Ada"))
	if !strings.Contains(result.stdout, "Deadline "+run.GetDateTime("deadline").Time().UTC().Format("15:04:05")+" UTC") {
		return fmt.Errorf("status does not show the server deadline:\n%s", result.output())
	}
	return nil
}

func (w *world) snapshotDirs() (map[string]string, error) {
	dirs, err := w.adaTaskDirs()
	if err != nil {
		return nil, err
	}
	heads := map[string]string{}
	for id, dir := range dirs {
		head, _ := gitOutput(dir, "rev-parse", "HEAD")
		marker, _ := os.ReadFile(filepath.Join(dir, "work-in-progress.txt"))
		heads[id] = head + "|" + string(marker)
	}
	return heads, nil
}

func (w *world) adaDeletedDir(name string) error {
	if err := w.started(w.person("Ada")); err != nil {
		return err
	}
	dirs, err := w.adaTaskDirs()
	if err != nil {
		return err
	}
	for id, dir := range dirs {
		if filepath.Base(dir) == name {
			w.loop().notes["deleted-task"] = id
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, "work-in-progress.txt"), []byte("unsaved work in "+id), 0o644); err != nil {
			return err
		}
	}
	before, err := w.snapshotDirs()
	if err != nil {
		return err
	}
	w.loop().notes["snapshot"] = fmt.Sprint(before)
	setWritable(filepath.Join(dirs[w.loop().notes["deleted-task"]]), true)
	return os.RemoveAll(dirs[w.loop().notes["deleted-task"]])
}

func (w *world) adaReruns() error {
	_, err := w.runCLI(w.person("Ada"), "", "", "start")
	return err
}

func (w *world) recloned(name string) error {
	taskID := w.loop().notes["deleted-task"]
	dir, err := w.taskDirOf(w.person("Ada"), taskID)
	if err != nil {
		return err
	}
	if filepath.Base(dir) != name {
		return fmt.Errorf("deleted %s, checking %s", name, dir)
	}
	root, err := gitOutput(dir, "rev-list", "--max-parents=0", "HEAD")
	if err != nil {
		return err
	}
	assignment, _ := w.assignmentFor(w.person("Ada"), taskID)
	if root != assignment.GetString("root_commit") {
		return fmt.Errorf("re-cloned root %s", root)
	}
	return nil
}

func (w *world) othersUntouched() error {
	after, err := w.snapshotDirs()
	if err != nil {
		return err
	}
	deleted := w.loop().notes["deleted-task"]
	for id, state := range after {
		if id == deleted {
			continue
		}
		if !strings.Contains(state, "unsaved work in "+id) || !strings.Contains(w.loop().notes["snapshot"], state) {
			return fmt.Errorf("%s changed: %s", id, state)
		}
	}
	return nil
}

func (w *world) foreignRepo(name string) error {
	work, err := w.workDir(w.person("Ada"))
	if err != nil {
		return err
	}
	dir := filepath.Join(work, "agentmark-"+loopSessionCode, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := gitIn(dir, "init", "-q"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("my own project\n"), 0o644); err != nil {
		return err
	}
	if err := gitIn(dir, "add", "mine.txt"); err != nil {
		return err
	}
	if err := gitIn(dir, "-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-q", "-m", "mine"); err != nil {
		return err
	}
	head, err := gitOutput(dir, "rev-parse", "HEAD")
	w.loop().notes["foreign-dir"], w.loop().notes["foreign-head"] = dir, head
	return err
}

func (w *world) foreignUntouched(message string) error {
	if err := w.cliPrints(message); err != nil {
		return err
	}
	dir := w.loop().notes["foreign-dir"]
	head, err := gitOutput(dir, "rev-parse", "HEAD")
	if err != nil || head != w.loop().notes["foreign-head"] {
		return fmt.Errorf("foreign repo changed: %s %v", head, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "TASK.md")); err == nil {
		return fmt.Errorf("TASK.md was written into the foreign repo")
	}
	return nil
}

func (w *world) bobRequestsAdaBundle() error {
	if err := w.started(w.person("Ada")); err != nil {
		return err
	}
	if err := w.joined(w.person("Bob")); err != nil {
		return err
	}
	assignment, err := w.assignmentFor(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	if _, err := w.deviceAPI(w.person("Ada"), http.MethodGet, "/api/am/assignments/"+assignment.Id+"/bundle", nil); err != nil {
		return err
	}
	w.loop().notes["owner-bundle"] = fmt.Sprint(w.loop().response.status)
	_, err = w.deviceAPI(w.person("Bob"), http.MethodGet, "/api/am/assignments/"+assignment.Id+"/bundle", nil)
	return err
}

func (w *world) bobGets404() error {
	if w.loop().notes["owner-bundle"] != "200" {
		return fmt.Errorf("owner bundle request answered %s", w.loop().notes["owner-bundle"])
	}
	if res := w.loop().response; res.status != http.StatusNotFound {
		return fmt.Errorf("Bob got %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) adaRunsMCP() error {
	if err := w.adaOpensTaskMD(); err != nil {
		return err
	}
	_, err := w.runCLI(w.person("Ada"), w.cwd(), "", "mcp")
	return err
}

func (w *world) mcpSnippets() error {
	text, err := w.readTaskFile("TASK.md")
	if err != nil {
		return err
	}
	token := ""
	for _, line := range strings.Split(text, "\n") {
		if _, after, ok := strings.Cut(line, "Authorization: Bearer "); ok {
			token = strings.TrimSpace(after)
		}
	}
	for _, want := range []string{"Claude Code:", "claude mcp add --transport http", "Codex (~/.codex/config.toml):", "Cursor (.cursor/mcp.json):", loopPublicURL + "/mcp", token} {
		if token == "" || !strings.Contains(w.output(), want) {
			return fmt.Errorf("mcp output lacks %q:\n%s", want, w.output())
		}
	}
	return nil
}

func (w *world) ossBasedTask(taskID string) error {
	toml := filepath.Join(w.taskDir(taskID), "task.toml")
	raw, err := os.ReadFile(toml)
	if err != nil {
		return err
	}
	pinned := string(raw) + "\n[source]\nrepo = \"https://github.com/example/reports\"\ncommit = \"0123456789abcdef0123456789abcdef01234567\"\nlicense = \"MIT\"\n"
	if err := os.WriteFile(toml, []byte(pinned), 0o644); err != nil {
		return err
	}
	return w.sync()
}

func (w *world) licenseUnchanged() error {
	if err := w.started(w.person("Ada")); err != nil {
		return err
	}
	dir, err := w.taskDirOf(w.person("Ada"), ossTask)
	if err != nil {
		return err
	}
	upstream, err := os.ReadFile(filepath.Join(w.taskDir(ossTask), "repo", "LICENSE"))
	if err != nil {
		return err
	}
	local, err := os.ReadFile(filepath.Join(dir, "LICENSE"))
	if err != nil {
		return err
	}
	if !bytes.Equal(upstream, local) {
		return fmt.Errorf("LICENSE differs from upstream")
	}
	return nil
}

func (w *world) taskMDProtected(path, note string) error {
	if note != api.ProtectedPathsNote {
		return fmt.Errorf("spec note %q differs from the server's %q", note, api.ProtectedPathsNote)
	}
	if err := w.adaOpensTaskMD(); err != nil {
		return err
	}
	text, err := w.readTaskFile("TASK.md")
	if err != nil {
		return err
	}
	if want := "Protected files (" + note + "): " + path; !strings.Contains(text, want) {
		return fmt.Errorf("TASK.md lacks %q:\n%s", want, text)
	}
	return nil
}

func (w *world) statusProtected(path string) error {
	if _, err := w.runCLI(w.person("Ada"), "", "", "status"); err != nil {
		return err
	}
	return w.cliPrints("protected (" + api.ProtectedPathsNote + "): " + path)
}
