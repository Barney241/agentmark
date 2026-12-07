package acceptance

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/taskpack"
)

var agentConfigFiles = []string{".mcp.json", "CLAUDE.md", ".claude/settings.json"}

var editorNoiseFiles = []string{".vscode/settings.json", ".DS_Store", "tmp/out.log"}

var unsafeDiffs = map[string]string{
	"a symlink (mode 120000)":             "diff --git a/link b/link\nnew file mode 120000\nindex 0000000..1f8a3c2\n--- /dev/null\n+++ b/link\n@@ -0,0 +1 @@\n+/etc/passwd\n\\ No newline at end of file\n",
	"a submodule (mode 160000)":           "diff --git a/vendor/lib b/vendor/lib\nnew file mode 160000\nindex 0000000..0123456\n--- /dev/null\n+++ b/vendor/lib\n@@ -0,0 +1 @@\n+Subproject commit 0123456789abcdef0123456789abcdef01234567\n",
	`the path "../../etc/passwd"`:         "diff --git a/../../etc/passwd b/../../etc/passwd\nnew file mode 100644\nindex 0000000..e69de29\n--- /dev/null\n+++ b/../../etc/passwd\n@@ -0,0 +1 @@\n+root::0:0::/root:/bin/sh\n",
	`the absolute path "/home/x/.bashrc"`: "diff --git a/home/x/.bashrc b/home/x/.bashrc\nnew file mode 100644\nindex 0000000..e69de29\n--- /dev/null\n+++ /home/x/.bashrc\n@@ -0,0 +1 @@\n+alias ls=rm\n",
}

func (w *world) registerGradingUpload(sc *godog.ScenarioContext) {
	sc.Step(`^task "([^"]*)" with runner kind "([^"]*)" in dir "([^"]*)", image "([^"]*)", vendored modules, allowed_paths (\[.*\]) and protected_paths (\[.*\])$`, w.gradingTask)
	sc.Step(`^hidden/ defines (\d+) test functions in "([^"]*)"$`, w.hiddenTestFunctions)
	sc.Step(`^Ada's diff contains (`+unsafeEntryPattern()+`)$`, w.adaDiffContains)
	sc.Step(`^a task whose test_cmd is "([^"]*)" and whose runners are go in "([^"]*)"$`, w.taskWithInformationalTestCmd)
	sc.Step(`^the upload gets 422 "unsafe_diff" and nothing is stored$`, w.unsafeDiffRejected)
	sc.Step(`^Ada's repo has new ".mcp.json", "CLAUDE.md", ".claude/settings.json", ".vscode/settings.json" and ".DS_Store", plus "tmp/out.log" matched by .gitignore$`, w.agentAndEditorConfig)
	sc.Step(`^none of them is in the uploaded diff or counted by scope_creep$`, w.configNotUploaded)
	sc.Step(`^diff_stats.setup_files lists ".mcp.json", "CLAUDE.md" and ".claude/settings.json" without their contents$`, w.setupFilesListed)
}

func unsafeEntryPattern() string {
	entries := make([]string, 0, len(unsafeDiffs))
	for entry := range unsafeDiffs {
		entries = append(entries, regexp.QuoteMeta(entry))
	}
	slices.Sort(entries)
	return strings.Join(entries, "|")
}

func (w *world) taskWithInformationalTestCmd(testCmd, dir string) error {
	if err := w.serve(); err != nil {
		return err
	}
	path := filepath.Join(w.taskDir(interruptTask), "task.toml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "test_cmd = ") {
			lines[i] = fmt.Sprintf("test_cmd = %q", testCmd)
		}
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return err
	}
	if err := w.sync(); err != nil {
		return err
	}
	task, err := taskpack.LoadTask(context.Background(), w.taskDir(interruptTask), taskpack.Options{})
	if err != nil {
		return err
	}
	definition := task.Definition
	if definition.TestCmd != testCmd || len(definition.Runners) != 1 || definition.Runners[0].Kind != "go" || definition.Runners[0].Dir != dir {
		return fmt.Errorf("task has test_cmd %q and runners %+v", definition.TestCmd, definition.Runners)
	}
	return w.taskWithTestCmd(testCmd)
}

var quotedList = regexp.MustCompile(`"([^"]*)"`)

func listOf(value string) []string {
	var items []string
	for _, match := range quotedList.FindAllStringSubmatch(value, -1) {
		items = append(items, match[1])
	}
	return items
}

func tomlList(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = fmt.Sprintf("%q", item)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func (w *world) gradingTask(taskID, kind, dir, image, allowed, protected string) error {
	if err := w.serve(); err != nil {
		return err
	}
	path := filepath.Join(w.taskDir(taskID), "task.toml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "allowed_paths = "):
			lines[i] = "allowed_paths = " + tomlList(listOf(allowed))
		case strings.HasPrefix(line, "protected_paths = "):
			lines[i] = "protected_paths = " + tomlList(listOf(protected))
		}
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return err
	}
	if err := w.sync(); err != nil {
		return err
	}
	task, err := taskpack.LoadTask(context.Background(), w.taskDir(taskID), taskpack.Options{})
	if err != nil {
		return err
	}
	definition := task.Definition
	if definition.Image != image || len(definition.Runners) != 1 || definition.Runners[0].Kind != kind || definition.Runners[0].Dir != dir {
		return fmt.Errorf("task %s has image %q and runners %+v", taskID, definition.Image, definition.Runners)
	}
	return w.goTaskFixture(taskID, image)
}

func (w *world) hiddenTestFunctions(count int, file string) error {
	var body strings.Builder
	body.WriteString("package auth\n\nimport \"testing\"\n")
	for i := range count {
		fmt.Fprintf(&body, "\nfunc Test%c(t *testing.T) {}\n", 'A'+i)
	}
	path := filepath.Join(w.taskDir(interruptTask), "hidden", file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(body.String()), 0o644); err != nil {
		return err
	}
	if err := w.sync(); err != nil {
		return err
	}
	return w.fixtureHiddenTests(count, file)
}

func (w *world) adaDiffContains(entry string) error {
	diff, ok := unsafeDiffs[entry]
	if !ok {
		return fmt.Errorf("no unsafe diff fixture for %s", entry)
	}
	if err := w.ensureSession(); err != nil {
		return err
	}
	ada := w.person("Ada")
	if err := w.started(ada); err != nil {
		return err
	}
	_, err := w.uploadViaAPI(ada, interruptTask, diff, "")
	return err
}

func (w *world) unsafeDiffRejected() error {
	res := w.loop().response
	if res.status != http.StatusUnprocessableEntity || res.field("error") != "unsafe_diff" {
		return fmt.Errorf("upload answered %d %s", res.status, res.body)
	}
	if submission, err := w.submissionFor(w.person("Ada"), interruptTask); err == nil {
		return fmt.Errorf("submission %s was stored", submission.Id)
	}
	assignment, err := w.assignmentFor(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	if assignment.GetString("status") == "submitted" {
		return fmt.Errorf("assignment marked submitted")
	}
	return nil
}

func (w *world) agentAndEditorConfig() error {
	if err := w.adaInsideTaskDir(loopSessionCode, "agentmark-"+loopSessionCode+"/1-login-rate-limit"); err != nil {
		return err
	}
	if err := w.threeFilesAndTranscript(); err != nil {
		return err
	}
	dir := w.cwd()
	files := map[string]string{".gitignore": "tmp/\n"}
	for _, name := range append(slices.Clone(agentConfigFiles), editorNoiseFiles...) {
		files[name] = "secret-ish setup for " + name + "\n"
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return w.adaConsents()
}

func (w *world) uploadedSubmission() (string, model.DiffStats, error) {
	submission, err := w.submissionFor(w.person("Ada"), interruptTask)
	if err != nil {
		return "", model.DiffStats{}, err
	}
	diff, err := w.storedDiff(submission)
	if err != nil {
		return "", model.DiffStats{}, err
	}
	var stats model.DiffStats
	if err := submission.UnmarshalJSONField("diff_stats", &stats); err != nil {
		return "", model.DiffStats{}, err
	}
	return diff, stats, nil
}

func (w *world) configNotUploaded() error {
	diff, stats, err := w.uploadedSubmission()
	if err != nil {
		return err
	}
	for _, name := range append(slices.Clone(agentConfigFiles), editorNoiseFiles...) {
		if strings.Contains(diff, "b/"+name) || slices.Contains(stats.Paths, name) {
			return fmt.Errorf("%s was uploaded", name)
		}
	}
	if !strings.Contains(diff, "b/limiter.go") {
		return fmt.Errorf("the real change is missing from the diff:\n%s", diff)
	}
	if err := w.setupFilesListed(); err != nil {
		return err
	}
	return pendingUntil("T4 grades scope_creep")()
}

func (w *world) setupFilesListed() error {
	diff, stats, err := w.uploadedSubmission()
	if err != nil {
		return err
	}
	listed := slices.Clone(stats.SetupFiles)
	slices.Sort(listed)
	want := slices.Clone(agentConfigFiles)
	slices.Sort(want)
	if !slices.Equal(listed, want) {
		return fmt.Errorf("setup_files %v, want %v", listed, want)
	}
	if strings.Contains(diff, "secret-ish setup") {
		return fmt.Errorf("setup file contents were uploaded")
	}
	return nil
}
