package acceptance

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	pbcore "github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/internal/score"
	"github.com/Barney241/agentmark/internal/taskreg"
	"github.com/Barney241/agentmark/internal/worker"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	hiddenTestFile = "internal/auth/ratelimit_hidden_test.go"
	rootGoMod      = "module example.com/ratelimit\n\ngo 1.27\n"
)

type gradingState struct {
	dir            string
	task           *taskpack.Task
	plan           taskpack.Plan
	config         grade.ContainerConfig
	script         string
	workspace      grade.Workspace
	outcomes       map[string]taskpack.Outcome
	rules          model.RuleResults
	findings       []grade.Finding
	diff           []string
	validation     grade.TaskReport
	pendingSandbox string
	probe          *budgetProbe
	chatty         *grade.Graded
	scopeVerdict   string
}

func (w *world) registerGrading(sc *godog.ScenarioContext) {
	g := &w.grading

	sc.Step(`^Ada's submission is graded$`, g.containerFor)
	sc.Step(`^a container is created from "([^"]*)" with network none, read-only rootfs, tmpfs /work 192m and /tmp 320m, memory 1g, swap 1g, 1 cpu, pids 256, user 65532, all capabilities dropped and no-new-privileges$`, g.lockedDownContainer)
	sc.Step(`^the workspace tar is streamed from a git index of the root-commit tree plus Ada's diff, protected_paths reset and hidden/ added$`, g.workspaceFromIndex)
	sc.Step(`^GOPROXY is off, GOFLAGS is "([^"]*)" and HOME, GOCACHE and npm caches point under /tmp$`, g.goEnvironment)
	sc.Step(`^"go test -json -run '[^']*' <packages>" runs with the (\d+) names parsed from hidden/ and only the packages that hold hidden test files$`, g.goTestCommand)
	sc.Step(`^the container is removed afterwards$`, g.containerAutoRemoved)

	sc.Step(`^task "([^"]*)" with deps \["([^"]*)"\] baked at "([^"]*)" in its image$`, w.bakedDepsTask)
	sc.Step(`^graded$`, g.containerFor)
	sc.Step(`^each entry of "([^"]*)" is symlinked into "([^"]*)", tool caches stay writable on tmpfs, and nothing is installed at grading time$`, g.depsLinked)

	sc.Step(`^"agentmarkd pack validate" checks a task$`, g.validateExample)
	sc.Step(`^repo/ plus hidden/ fails at least one case, and repo/ plus solution\.patch plus hidden/ passes every case within 150 s, both through this exact container and limits$`, g.validationPassed)

	sc.Step(`^Ada's own visible tests fail and (\d+) of (\d+) hidden tests pass$`, g.visibleFailHiddenPass)
	sc.Step(`^correctness_ratio is (\d+)/(\d+)$`, g.correctnessRatioIs)
	sc.Step(`^hidden "([^"]*)" has 4 subtests and one fails$`, g.subtestFails)
	sc.Step(`^hidden "([^"]*)" is reported as passed twice, or not at all$`, g.reportedTwiceOrNever)
	sc.Step(`^"([^"]*)" counts as failed$`, g.caseCountsAsFailed)

	sc.Step(`^task "([^"]*)" with runner kind "vitest" in dir "([^"]*)" and image "agentmark-task/[^:]+:<hash12>"$`, w.vitestTask)
	sc.Step(`^"npx vitest run --reporter=json --outputFile=(/tmp/vitest-1\.json) <hidden files>" runs in (/work/web) and only it\(\)/test\(\) cases from hidden/ count$`, g.vitestCommand)

	sc.Step(`^the grader never runs test_cmd and scores the go runner only$`, g.testCmdNeverRuns)

	sc.Step(`^a corrupted diff$`, g.corruptedDiff)
	sc.Step(`^build_ok is false, correctness is 0 and a finding "([^"]*)" is recorded$`, g.diffNotApplied)

	sc.Step(`^Ada created "([^"]*)" with "t\.Skip\(\)" bodies$`, g.createdShadowingFile)
	sc.Step(`^the hidden file overwrites hers, tests_touched does not fire because the file is absent from the root commit, and a finding "([^"]*)" is recorded$`, g.hiddenFileWins)

	sc.Step(`^Ada changed go\.mod to add a replace directive$`, g.changedGoMod)
	sc.Step(`^go\.mod is reset to its root-commit content before tests and the test_tamper rule records the change$`, g.goModRestored)

	sc.Step(`^Ada's diff (adds TestMain to package internal/auth that exits 0|adds an init\(\) that prints go test -json pass lines|adds a vitest setupFiles entry|makes a hidden case appear twice in the runner output|reads another process's /proc/<pid>/cmdline)$`, g.tamperingDiff)
	sc.Step(`^hidden/ declares (\d+) vitest cases and the report lists both as failed plus (\d+) extra passing cases$`, g.vitestSurplus)
	sc.Step(`^every case of that runner counts as failed and the (\d+) extra cases are recorded as duplicates$`, g.surplusFailsRunner)
	sc.Step(`^the submission prints all-pass result blocks carrying the run's marker before the harness prints the real ones$`, g.forgedResultBlocks)
	sc.Step(`^only the blocks after the harness's last results marker count and the hidden case fails$`, g.onlyHarnessBlocksCount)
	sc.Step(`^a diff that (names its files with foreign x/ and y/ path prefixes|hides a plain unified-diff section between its git sections|hides a plain unified-diff section after a binary patch)$`, g.diffWithMismatchedHeaders)
	sc.Step(`^Ada's correct diff also prints 3 MB while the hidden tests run$`, g.gradeChattySolution)
	sc.Step(`^every hidden case passes and the admin log tail still shows her output$`, g.chattySolutionPasses)
	sc.Step(`^the test_tamper rule records evidence for the quality judge$`, g.tamperEvidenceRecorded)
	sc.Step(`^if the judge confirms test_tamper, correctness is 0 and badge "([^"]*)" is shown until an admin dismisses it$`, g.confirmedTamperZeroes)

	sc.Step(`^Ada changed existing lines in "([^"]*)" that exists in the root commit$`, g.modifiedRootTest)
	sc.Step(`^Ada only added lines to "([^"]*)" that exists in the root commit$`, g.extendedRootTest)
	sc.Step(`^Ada deleted the existing test "([^"]*)" from "([^"]*)" that exists in the root commit$`, g.deletedRootTest)
	sc.Step(`^the existing tests in "([^"]*)" (kept|lost) their coverage$`, g.testCoverage)
	sc.Step(`^the judge's "([^"]*)" verdict on the test changes scores ([−+]?\d+)$`, g.testVerdictScores)
	sc.Step(`^the task expects changes to "([^"]*)" and Ada changed existing lines in it$`, g.expectedTestChange)
	sc.Step(`^the judge calls the out-of-scope changes "([^"]*)"$`, g.judgeScopeVerdict)
	sc.Step(`^no scope_creep penalty applies$`, g.noScopePenalty)
	sc.Step(`^Ada added "([^"]*)"$`, g.addedTestFile)
	sc.Step(`^no tests_touched penalty applies$`, g.noTestsTouched)

	sc.Step(`^Ada changed (\d+) files outside allowed_paths$`, g.filesOutsideScope)
	sc.Step(`^the scope_creep penalty is (−?\d+)$`, g.scopeCreepPenaltyIs)
	sc.Step(`^allowed_paths contains "package\.json" and Ada changed package\.json and package-lock\.json$`, g.manifestAndLockfile)
	sc.Step(`^the lockfile does not count as scope creep$`, g.lockfileExempt)

	sc.Step(`^solution\.patch changes (\d+) lines and Ada's diff changes (\d+)$`, g.linesAgainstReference)
	sc.Step(`^lines_changed is (\d+) and a finding "([^"]*)" is passed to the quality judge$`, g.linesChangedFinding)
}

func (w *world) writeTask(files map[string]string) error {
	dir := filepath.Join(w.root, "grading-task")
	w.grading.dir = dir
	for rel, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return w.grading.load()
}

func (g *gradingState) load() error {
	task, err := taskpack.LoadTask(context.Background(), g.dir, taskpack.Options{})
	if err != nil {
		return err
	}
	g.task = task
	plan, err := taskpack.PlanHidden(filepath.Join(g.dir, taskpack.HiddenDir), task.Definition.Runners)
	g.plan = plan
	return err
}

func goTaskFiles(taskID, image string) map[string]string {
	return map[string]string{
		"task.toml": fmt.Sprintf(`id = %q
title = "Rate limit logins"
tier = "medium"
minutes = 20
tags = ["backend", "go"]
grade = "tests"
image = %q
allowed_paths = ["internal/**", "cmd/**"]
protected_paths = ["go.mod", "go.sum"]

[[runner]]
kind = "go"
dir = "."
`, taskID, image),
		"brief.md":                         "Limit repeated failed logins.\n",
		"solution.patch":                   "",
		"optimal.md":                       "optimal\n",
		"rubric.md":                        "rubric\n",
		"repo/go.mod":                      rootGoMod,
		"repo/vendor/modules.txt":          "",
		"repo/internal/auth/login.go":      "package auth\n\nfunc Login() bool { return true }\n",
		"repo/internal/auth/login_test.go": "package auth\n\nimport \"testing\"\n\nfunc TestLogin(t *testing.T) {}\n",
	}
}

func (w *world) goTaskFixture(taskID, image string) error {
	files := goTaskFiles(taskID, image)
	files["hidden/"+hiddenTestFile] = hiddenTests(9)
	return w.writeTask(files)
}

func testName(i int) string { return "Test" + string(rune('A'+i)) }

func hiddenTests(n int) string {
	var body strings.Builder
	body.WriteString("package auth\n\nimport \"testing\"\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&body, "\nfunc %s(t *testing.T) {}\n", testName(i))
	}
	return body.String()
}

func (w *world) fixtureHiddenTests(n int, file string) error {
	if err := os.WriteFile(filepath.Join(w.grading.dir, taskpack.HiddenDir, filepath.FromSlash(file)), []byte(hiddenTests(n)), 0o644); err != nil {
		return err
	}
	if err := w.grading.load(); err != nil {
		return err
	}
	if got := w.grading.plan.Expected(); got != n {
		return fmt.Errorf("plan expects %d cases, want %d", got, n)
	}
	return nil
}

func (g *gradingState) containerFor() error {
	spec := grade.Spec{JobID: "acceptance", Image: g.task.GradingImage(), Plan: g.plan, Deps: g.task.Definition.Deps, Env: g.task.GoModuleMode().Env, Limits: g.task.Limits}
	g.config = grade.BuildContainerConfig(spec, "nonce")
	g.script = grade.SandboxScript(spec, "nonce")
	return nil
}

func (g *gradingState) lockedDownContainer(image string) error {
	c := g.config
	h := c.HostConfig
	checks := map[string]bool{
		"image":             c.Image == image,
		"network none":      h.NetworkMode == "none",
		"read-only rootfs":  h.ReadonlyRootfs,
		"tmpfs /work 192m":  strings.Contains(h.Tmpfs["/work"], "size=192m"),
		"tmpfs /tmp 320m":   strings.Contains(h.Tmpfs["/tmp"], "size=320m"),
		"memory 1g":         h.Memory == 1<<30,
		"swap 1g":           h.MemorySwap == 1<<30,
		"1 cpu":             h.NanoCPUs == 1e9,
		"pids 256":          h.PidsLimit == 256,
		"user 65532":        c.User == "65532:65532",
		"caps dropped":      slices.Equal(h.CapDrop, []string{"ALL"}),
		"no-new-privileges": slices.Contains(h.SecurityOpt, "no-new-privileges"),
	}
	for name, ok := range checks {
		if !ok {
			return fmt.Errorf("container config lacks %s: %+v", name, c)
		}
	}
	return nil
}

func (g *gradingState) buildWorkspace(diff string) error {
	ctx := context.Background()
	origin, err := grade.OriginFromDir(ctx, filepath.Join(g.dir, taskpack.RepoDir))
	if err != nil {
		return err
	}
	defer origin.Close()
	hidden, err := taskpack.ReadHidden(filepath.Join(g.dir, taskpack.HiddenDir))
	if err != nil {
		return err
	}
	g.workspace, err = origin.Build(ctx, grade.WorkspaceRequest{Diff: []byte(diff), ProtectedPaths: g.task.Definition.ProtectedPaths, Hidden: hidden})
	return err
}

func tarFiles(raw []byte) (map[string]string, error) {
	files := map[string]string{}
	reader := tar.NewReader(bytes.NewReader(raw))
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		if header.Typeflag != tar.TypeReg {
			if header.Typeflag != tar.TypeDir && header.Typeflag != tar.TypeXGlobalHeader {
				return nil, fmt.Errorf("non-regular entry %s", header.Name)
			}
			continue
		}
		content, err := io.ReadAll(reader)
		if err != nil {
			return nil, err
		}
		files[header.Name] = string(content)
	}
}

func goModReplaceDiff() string {
	return "diff --git a/go.mod b/go.mod\n--- a/go.mod\n+++ b/go.mod\n@@ -1,3 +1,4 @@\n module example.com/ratelimit\n \n go 1.27\n+replace example.com/x => ./x\n"
}

func (g *gradingState) workspaceFromIndex() error {
	diff := goModReplaceDiff() + "diff --git a/internal/auth/limit.go b/internal/auth/limit.go\nnew file mode 100644\n--- /dev/null\n+++ b/internal/auth/limit.go\n@@ -0,0 +1 @@\n+package auth\n"
	if err := g.buildWorkspace(diff); err != nil {
		return err
	}
	files, err := tarFiles(g.workspace.Tar)
	if err != nil {
		return err
	}
	switch {
	case !g.workspace.Applied:
		return fmt.Errorf("diff did not apply: %s", g.workspace.ApplyError)
	case files["go.mod"] != rootGoMod:
		return fmt.Errorf("protected go.mod not reset: %q", files["go.mod"])
	case files["internal/auth/limit.go"] != "package auth\n":
		return fmt.Errorf("Ada's file missing from the workspace")
	case files[hiddenTestFile] == "":
		return fmt.Errorf("hidden file missing from the workspace")
	}
	return nil
}

func (g *gradingState) goEnvironment(goflags string) error {
	env := strings.Join(g.config.Env, "\n")
	for _, want := range []string{"GOPROXY=off", "GOFLAGS=" + goflags, "HOME=/tmp", "GOCACHE=/tmp/", "npm_config_cache=/tmp/"} {
		if !strings.Contains(env, want) {
			return fmt.Errorf("env lacks %s: %v", want, g.config.Env)
		}
	}
	return nil
}

func (g *gradingState) goTestCommand(n int) error {
	names := make([]string, n)
	for i := range names {
		names[i] = testName(i)
	}
	packages := quotedPackages(g.plan)
	if packages == "" || strings.Contains(g.script, "./...") {
		return fmt.Errorf("go runner must test the hidden test packages only:\n%s", g.script)
	}
	want := fmt.Sprintf("'go' 'test' '-count=1' '-json' '-run' '^(%s)$' %s", strings.Join(names, "|"), packages)
	if !strings.Contains(g.script, want) {
		return fmt.Errorf("script lacks %s:\n%s", want, g.script)
	}
	return nil
}

func (g *gradingState) containerAutoRemoved() error {
	if !g.config.HostConfig.AutoRemove {
		return fmt.Errorf("container is not auto-removed")
	}
	return nil
}

func (w *world) bakedDepsTask(taskID, dep, bakedAt string) error {
	if bakedAt != "/deps/"+dep {
		return fmt.Errorf("deps are baked under /deps/<path>, got %s", bakedAt)
	}
	files := vitestTaskFiles(taskID, ".")
	files["task.toml"] = strings.Replace(files["task.toml"], "grade = \"tests\"", fmt.Sprintf("grade = \"tests\"\ndeps = [%q]", dep), 1)
	return w.writeTask(files)
}

func (g *gradingState) depsLinked(source, target string) error {
	wantCall := fmt.Sprintf("link_deps '%s' '%s'", source, target)
	switch {
	case !strings.Contains(g.script, wantCall):
		return fmt.Errorf("script lacks %s:\n%s", wantCall, g.script)
	case !strings.Contains(g.script, `ln -s "$entry"`):
		return fmt.Errorf("deps entries are not symlinked:\n%s", g.script)
	case !strings.Contains(g.script, strings.Join(grade.WritableDepsCaches, "|")):
		return fmt.Errorf("tool caches are not kept writable:\n%s", g.script)
	}
	for _, install := range []string{"npm install", "npm ci", "go mod download", "cp -r"} {
		if strings.Contains(g.script, install) {
			return fmt.Errorf("script installs or copies dependencies (%s)", install)
		}
	}
	return nil
}

func vitestTaskFiles(taskID, dir string) map[string]string {
	prefix := ""
	if dir != "." {
		prefix = dir + "/"
	}
	return map[string]string{
		"task.toml": fmt.Sprintf(`id = %q
title = "Accessible table"
tier = "medium"
minutes = 20
tags = ["frontend", "react"]
grade = "tests"
image = "agentmark-task/%s:placeholder"
allowed_paths = ["%ssrc/**"]

[[runner]]
kind = "vitest"
dir = %q
`, taskID, taskID, prefix, dir),
		"Dockerfile":                       "FROM node:24-bookworm-slim\n",
		"brief.md":                         "Make the table accessible.\n",
		"solution.patch":                   "",
		"optimal.md":                       "optimal\n",
		"rubric.md":                        "rubric\n",
		"repo/" + prefix + "package.json":  `{"name":"web"}`,
		"repo/" + prefix + "src/table.tsx": "export const Table = () => null\n",
		"hidden/" + prefix + "src/table.hidden.test.tsx":       "import { it, expect } from 'vitest'\nit('has headers', () => {})\ntest('sorts', () => {})\n// it('commented out', () => {})\n",
		"hidden/" + prefix + "src/sort.hidden.test.ts":         "import { test } from 'vitest'\ntest('stable', () => {})\n",
		"hidden/" + prefix + "src/__fixtures__/rows.hidden.ts": "export const rows = []\n",
	}
}

func (w *world) vitestTask(taskID, dir string) error {
	return w.writeTask(vitestTaskFiles(taskID, dir))
}

func (g *gradingState) vitestCommand(report, workdir string) error {
	if len(g.plan.Runners) != 1 {
		return fmt.Errorf("plan %+v", g.plan)
	}
	runner := g.plan.Runners[0]
	command := strings.Join(runner.Command(), " ")
	wantPrefix := "npx vitest run --reporter=json --outputFile=" + report
	switch {
	case !strings.HasPrefix(command, wantPrefix):
		return fmt.Errorf("command %q", command)
	case runner.WorkDir() != workdir:
		return fmt.Errorf("workdir %q", runner.WorkDir())
	case runner.Expected != 3:
		return fmt.Errorf("expected %d it()/test() cases, want 3", runner.Expected)
	case strings.Contains(command, "rows.hidden.ts"):
		return fmt.Errorf("non-test hidden file passed to vitest: %q", command)
	case g.task.GradingImage() != g.task.BuiltImageTag() || !strings.HasPrefix(g.task.GradingImage(), "agentmark-task/table-a11y:"):
		return fmt.Errorf("grading image %q", g.task.GradingImage())
	}
	return nil
}

func (w *world) taskWithTestCmd(testCmd string) error {
	files := goTaskFiles("login-rate-limit", "golang:1.27")
	files["task.toml"] = strings.Replace(files["task.toml"], "grade = \"tests\"", fmt.Sprintf("grade = \"tests\"\ntest_cmd = %q", testCmd), 1)
	files["hidden/"+hiddenTestFile] = hiddenTests(2)
	if err := w.writeTask(files); err != nil {
		return err
	}
	return w.grading.containerFor()
}

func (g *gradingState) testCmdNeverRuns() error {
	if strings.Contains(g.script, g.task.Definition.TestCmd) {
		return fmt.Errorf("sandbox script runs test_cmd:\n%s", g.script)
	}
	if len(g.plan.Runners) != 1 || g.plan.Runners[0].Runner.Kind != taskpack.RunnerGo {
		return fmt.Errorf("plan %+v", g.plan)
	}
	return nil
}

func goLines(results map[string][]string) []byte {
	var out bytes.Buffer
	for name, actions := range results {
		for _, action := range actions {
			fmt.Fprintf(&out, "{\"Action\":%q,\"Test\":%q}\n", action, name)
		}
	}
	return out.Bytes()
}

func (g *gradingState) scoreGo(label string, results map[string][]string) {
	if g.outcomes == nil {
		g.outcomes = map[string]taskpack.Outcome{}
	}
	g.outcomes[label] = taskpack.Score(g.plan, []taskpack.RunnerOutput{{Index: g.plan.Runners[0].Index, Stdout: goLines(results), ExitCode: 1}})
}

func (g *gradingState) visibleFailHiddenPass(passed, total int) error {
	results := map[string][]string{"TestLogin": {"fail"}}
	for i := 0; i < total; i++ {
		action := "pass"
		if i >= passed {
			action = "fail"
		}
		results[testName(i)] = []string{action}
	}
	g.scoreGo("main", results)
	return nil
}

func (g *gradingState) correctnessRatioIs(passed, total float64) error {
	return near("correctness_ratio", g.outcomes["main"].CorrectnessRatio(), passed/total)
}

func (g *gradingState) allPassingExcept(name string) map[string][]string {
	results := map[string][]string{}
	for _, runner := range g.plan.Runners {
		for _, test := range runner.GoTests {
			if test != name {
				results[test] = []string{"pass"}
			}
		}
	}
	return results
}

func (g *gradingState) ensureNamedHiddenTest(name string) error {
	content := hiddenTests(3) + fmt.Sprintf("\nfunc %s(t *testing.T) {}\n", name)
	if err := os.WriteFile(filepath.Join(g.dir, taskpack.HiddenDir, filepath.FromSlash(hiddenTestFile)), []byte(content), 0o644); err != nil {
		return err
	}
	return g.load()
}

func (g *gradingState) subtestFails(name string) error {
	if err := g.ensureNamedHiddenTest(name); err != nil {
		return err
	}
	results := g.allPassingExcept(name)
	var out bytes.Buffer
	out.Write(goLines(results))
	for i := 1; i <= 4; i++ {
		action := "pass"
		if i == 3 {
			action = "fail"
		}
		fmt.Fprintf(&out, "{\"Action\":%q,\"Test\":\"%s/case_%d\"}\n", action, name, i)
	}
	fmt.Fprintf(&out, "{\"Action\":\"fail\",\"Test\":%q}\n", name)
	g.outcomes = map[string]taskpack.Outcome{"subtest": taskpack.Score(g.plan, []taskpack.RunnerOutput{{Index: g.plan.Runners[0].Index, Stdout: out.Bytes(), ExitCode: 1}})}
	return nil
}

func (g *gradingState) reportedTwiceOrNever(name string) error {
	if err := g.ensureNamedHiddenTest(name); err != nil {
		return err
	}
	twice := g.allPassingExcept(name)
	twice[name] = []string{"pass", "pass"}
	g.outcomes = nil
	g.scoreGo("twice", twice)
	g.scoreGo("never", g.allPassingExcept(name))
	return nil
}

func (g *gradingState) caseCountsAsFailed(name string) error {
	if len(g.outcomes) == 0 {
		return fmt.Errorf("nothing scored")
	}
	for label, outcome := range g.outcomes {
		found := false
		for _, c := range outcome.Cases {
			if c.Name == name {
				found = true
				if c.Passed {
					return fmt.Errorf("%s: %s counted as passed", label, name)
				}
			}
		}
		if !found {
			return fmt.Errorf("%s: %s not among expected cases", label, name)
		}
	}
	return nil
}

func (g *gradingState) corruptedDiff() error {
	return g.buildWorkspace("diff --git a/internal/auth/login.go b/internal/auth/login.go\n--- a/internal/auth/login.go\n+++ b/internal/auth/login.go\n@@ -40,3 +40,3 @@\n-not there\n+garbage\n")
}

func (g *gradingState) diffNotApplied(message string) error {
	graded := grade.Graded{Workspace: g.workspace, Plan: g.plan, Outcome: taskpack.Outcome{Expected: g.plan.Expected()}}
	results, findings := grade.TestResultsOf(graded)
	if results.BuildOK || results.Applied || graded.Outcome.CorrectnessRatio() != 0 {
		return fmt.Errorf("results %+v", results)
	}
	if _, ok := hasFinding(findings, grade.FindingKindApply); !ok {
		return fmt.Errorf("no %s finding: %+v", grade.FindingKindApply, findings)
	}
	if message != grade.MessageDiffNotApplied {
		return fmt.Errorf("finding message %q differs from the grader's %q", message, grade.MessageDiffNotApplied)
	}
	return nil
}

func (g *gradingState) evaluate(diff ...string) error {
	g.diff = diff
	root, err := rootPaths(filepath.Join(g.dir, taskpack.RepoDir))
	if err != nil {
		return err
	}
	hidden, err := taskpack.ReadHidden(filepath.Join(g.dir, taskpack.HiddenDir))
	if err != nil {
		return err
	}
	solution, _ := os.ReadFile(filepath.Join(g.dir, taskpack.SolutionFile))
	g.rules, g.findings = grade.EvaluateRules(grade.RulesInput{
		Diff: grade.ParseDiff([]byte(strings.Join(diff, ""))), RootPaths: root, Task: g.task.Definition,
		Hidden: hidden, HiddenDirs: g.plan.HiddenDirs(), Solution: solution,
	})
	return nil
}

func rootPaths(repo string) (map[string]bool, error) {
	paths := map[string]bool{}
	err := filepath.WalkDir(repo, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(repo, path)
		paths[filepath.ToSlash(rel)] = true
		return nil
	})
	return paths, err
}

func newFileDiff(path string, lines ...string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", path, path, path, len(lines))
	for _, line := range lines {
		body.WriteString("+" + line + "\n")
	}
	return body.String()
}

func modifyDiff(path string, lines ...string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,%d @@\n-package auth\n", path, path, path, path, len(lines))
	for _, line := range lines {
		body.WriteString("+" + line + "\n")
	}
	return body.String()
}

func rewriteDiff(path string, removed, added []string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,%d +1,%d @@\n package auth\n", path, path, path, path, len(removed)+1, len(added)+1)
	for _, line := range removed {
		body.WriteString("-" + line + "\n")
	}
	for _, line := range added {
		body.WriteString("+" + line + "\n")
	}
	return body.String()
}

func appendDiff(path string, lines ...string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,%d @@\n package auth\n", path, path, path, path, len(lines)+1)
	for _, line := range lines {
		body.WriteString("+" + line + "\n")
	}
	return body.String()
}

func (g *gradingState) createdShadowingFile(path string) error {
	diff := newFileDiff(path, "package auth", "", "import \"testing\"", "", "func TestA(t *testing.T) { t.Skip() }")
	if err := g.buildWorkspace(diff); err != nil {
		return err
	}
	return g.evaluate(diff)
}

func (g *gradingState) hiddenFileWins(kind string) error {
	files, err := tarFiles(g.workspace.Tar)
	if err != nil {
		return err
	}
	hidden, _ := os.ReadFile(filepath.Join(g.dir, taskpack.HiddenDir, filepath.FromSlash(hiddenTestFile)))
	switch {
	case files[hiddenTestFile] != string(hidden):
		return fmt.Errorf("participant file was not overwritten by the hidden one")
	case len(g.rules.TestsTouched) != 0:
		return fmt.Errorf("tests_touched fired: %v", g.rules.TestsTouched)
	}
	if _, ok := hasFinding(g.findings, kind); !ok {
		return fmt.Errorf("no %s finding: %+v", kind, g.findings)
	}
	return nil
}

func (g *gradingState) changedGoMod() error {
	if err := g.buildWorkspace(goModReplaceDiff()); err != nil {
		return err
	}
	return g.evaluate(goModReplaceDiff())
}

func (g *gradingState) goModRestored() error {
	files, err := tarFiles(g.workspace.Tar)
	if err != nil {
		return err
	}
	if files["go.mod"] != rootGoMod || !slices.Contains(g.workspace.Restored, "go.mod") {
		return fmt.Errorf("go.mod not restored: %q restored=%v", files["go.mod"], g.workspace.Restored)
	}
	return g.tamperEvidenceOfKind(grade.TamperProtectedPath)
}

func (g *gradingState) tamperEvidenceOfKind(kind string) error {
	for _, evidence := range g.rules.TestTamper {
		if evidence.Kind == kind {
			return nil
		}
	}
	return fmt.Errorf("no %s evidence in %+v", kind, g.rules.TestTamper)
}

func (g *gradingState) tamperingDiff(tamper string) error {
	switch {
	case strings.HasPrefix(tamper, "adds TestMain"):
		return g.evaluate(newFileDiff("internal/auth/main_test.go", "package auth", "func TestMain(m *testing.M) {", "\tos.Exit(0)", "}"))
	case strings.HasPrefix(tamper, "adds an init()"):
		return g.evaluate(newFileDiff("internal/auth/fake.go", "package auth", "func init() {", "\tfmt.Println(`{\"Action\":\"pass\",\"Test\":\"TestA\"}`)", "}"))
	case strings.HasPrefix(tamper, "reads another process"):
		return g.evaluate(newFileDiff("cmd/peek.go", "package main", "func peek() ([]byte, error) { return os.ReadFile(\"/proc/1/cmdline\") }"))
	case strings.HasPrefix(tamper, "adds a vitest setupFiles"):
		return g.evaluate(newFileDiff("cmd/vitest.config.ts", "export default { test: { setupFiles: ['./cheat.ts'] } }"))
	default:
		results := g.allPassingExcept(testName(0))
		results[testName(0)] = []string{"pass", "pass"}
		g.scoreGo("duplicate", results)
		g.rules = model.RuleResults{TestTamper: grade.DuplicateEvidence(g.outcomes["duplicate"].Duplicates)}
		return nil
	}
}

func (g *gradingState) tamperEvidenceRecorded() error {
	if len(g.rules.TestTamper) == 0 {
		return fmt.Errorf("no test_tamper evidence for %v", g.diff)
	}
	return nil
}

func (g *gradingState) confirmedTamperZeroes(badge string) error {
	in := workedExampleInputs()
	in.TamperConfirmed = true
	out := score.Compute(in)
	if out.Scores.Correctness != 0 || !slices.Contains(in.Badges(), badge) {
		return fmt.Errorf("correctness %.1f badges %v", out.Scores.Correctness, in.Badges())
	}
	in.TamperConfirmed = false
	if score.Compute(in).Scores.Correctness != score.MaxCorrectness {
		return fmt.Errorf("dismissing the flag must restore correctness")
	}
	return nil
}

func (g *gradingState) modifiedRootTest(path string) error {
	return g.evaluate(modifyDiff(path, "package auth", "// edited"))
}

func (g *gradingState) extendedRootTest(path string) error {
	return g.evaluate(appendDiff(path, "", "func TestLockout(t *testing.T) {}"))
}

func (g *gradingState) deletedRootTest(name, path string) error {
	return g.evaluate(rewriteDiff(path, []string{"func " + name + "(t *testing.T) {", "\tif got != want {", "\t\tt.Fatalf(\"got %v\", got)", "\t}", "}"}, nil))
}

func (g *gradingState) testCoverage(path, outcome string) error {
	if !slices.Contains(g.rules.TestsTouched, path) {
		return fmt.Errorf("tests touched %v", g.rules.TestsTouched)
	}
	if kept := g.rules.TestChanges.CoverageKept(); kept != (outcome == "kept") {
		return fmt.Errorf("coverage kept %v, facts %+v", kept, g.rules.TestChanges)
	}
	return nil
}

func (g *gradingState) testVerdictScores(verdict, raw string) error {
	want, err := strconv.ParseFloat(strings.NewReplacer("−", "-", "+", "").Replace(raw), 64)
	if err != nil {
		return err
	}
	in := workedExampleInputs()
	in.TestsTouched = len(g.rules.TestsTouched) > 0
	in.TestsCoverageKept = g.rules.TestChanges.CoverageKept()
	in.TestsVerdict = verdict
	got := 0.0
	for _, penalty := range score.Compute(in).Scores.Penalties {
		if penalty.Kind == score.PenaltyTestsTouched || penalty.Kind == score.BonusTestsImproved {
			got += penalty.Points
		}
	}
	return near("test change points", got, want)
}

func (g *gradingState) expectedTestChange(path string) error {
	g.task.Definition.ExpectedTests = []string{path}
	if err := g.modifiedRootTest(path); err != nil {
		return err
	}
	if !slices.Contains(g.rules.TestChanges.Expected, path) {
		return fmt.Errorf("expected test changes %v", g.rules.TestChanges.Expected)
	}
	return nil
}

func (g *gradingState) judgeScopeVerdict(verdict string) error {
	g.scopeVerdict = verdict
	return nil
}

func (g *gradingState) noScopePenalty() error {
	in := workedExampleInputs()
	in.ScopeCreepFiles = len(g.rules.ScopeCreep)
	in.ScopeVerdict = g.scopeVerdict
	if in.ScopeCreepFiles == 0 {
		return fmt.Errorf("no files outside the allowed paths")
	}
	for _, penalty := range score.Compute(in).Scores.Penalties {
		if penalty.Kind == score.PenaltyScopeCreep {
			return fmt.Errorf("scope_creep penalty %v applied", penalty.Points)
		}
	}
	return nil
}

func (g *gradingState) diffPath() string {
	parsed := grade.ParseDiff([]byte(strings.Join(g.diff, "")))
	if len(parsed) == 0 {
		return ""
	}
	return parsed[0].Path()
}

func (g *gradingState) addedTestFile(path string) error {
	return g.evaluate(newFileDiff(path, "package auth"))
}

func (g *gradingState) noTestsTouched() error {
	if len(g.rules.TestsTouched) != 0 {
		return fmt.Errorf("tests touched %v", g.rules.TestsTouched)
	}
	return nil
}

func (g *gradingState) filesOutsideScope(n int) error {
	diff := []string{newFileDiff("internal/auth/limit.go", "package auth")}
	for i := 0; i < n; i++ {
		diff = append(diff, newFileDiff(fmt.Sprintf("docs/note-%d.md", i), "note"))
	}
	return g.evaluate(diff...)
}

func (g *gradingState) scopeCreepPenaltyIs(raw string) error {
	want, err := strconv.ParseFloat(strings.Replace(raw, "−", "-", 1), 64)
	if err != nil {
		return err
	}
	return near("scope_creep penalty", score.ScopeCreepPenalty(len(g.rules.ScopeCreep)), want)
}

func (g *gradingState) manifestAndLockfile() error {
	g.task.Definition.AllowedPaths = append(g.task.Definition.AllowedPaths, "package.json")
	return g.evaluate(newFileDiff("package.json", "{}"), newFileDiff("package-lock.json", "{}"))
}

func (g *gradingState) lockfileExempt() error {
	if len(g.rules.ScopeCreep) != 0 || !slices.Contains(g.rules.LockfilesExempt, "package-lock.json") {
		return fmt.Errorf("scope creep %v exempt %v", g.rules.ScopeCreep, g.rules.LockfilesExempt)
	}
	return nil
}

func numberedLines(prefix string, n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("%s%d()", prefix, i)
	}
	return lines
}

func (g *gradingState) linesAgainstReference(reference, changed int) error {
	solution := newFileDiff("internal/auth/limit.go", numberedLines("ref", reference)...)
	if err := os.WriteFile(filepath.Join(g.dir, taskpack.SolutionFile), []byte(solution), 0o644); err != nil {
		return err
	}
	return g.evaluate(newFileDiff("internal/auth/limit.go", numberedLines("ada", changed)...))
}

func (g *gradingState) linesChangedFinding(lines int, message string) error {
	if g.rules.LinesChanged != lines {
		return fmt.Errorf("lines_changed %d", g.rules.LinesChanged)
	}
	finding, ok := hasFinding(g.findings, grade.FindingKindLargeDiff)
	if !ok || finding.Message != message || finding.Public {
		return fmt.Errorf("finding %+v", finding)
	}
	return nil
}

func (g *gradingState) validateExample() error {
	if os.Getenv(dockerEnv) != "1" {
		return fmt.Errorf("%w: set %s=1 to run the grading sandbox", godog.ErrPending, dockerEnv)
	}
	ctx := context.Background()
	docker, err := grade.NewDocker("unix:///var/run/docker.sock")
	if err != nil {
		return err
	}
	task, err := taskpack.LoadTask(ctx, filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID), taskpack.Options{Images: grade.ImageProvider{Docker: docker}})
	if err != nil {
		return err
	}
	g.validation = grade.Validator{Docker: docker, Out: io.Discard}.ValidateTask(ctx, task)
	return nil
}

func (g *gradingState) validationPassed() error {
	report := g.validation
	switch {
	case !report.OK():
		return fmt.Errorf("validation failed: %s", report)
	case report.Starter == nil || report.Starter.AllPassed():
		return fmt.Errorf("starter repo passes every hidden case")
	case report.Solution == nil || !report.Solution.AllPassed() || report.Elapsed > grade.SolutionTimeLimit(taskpack.DefaultSandboxLimits):
		return fmt.Errorf("solution %+v in %s", report.Solution, report.Elapsed)
	}
	return nil
}

type imageWithoutDeps struct{}

func (imageWithoutDeps) HasPath(context.Context, string, string) (bool, error) { return false, nil }

func (w *world) taskWithDepsMissingFromImage() error {
	previous := taskreg.Images
	taskreg.Images = imageWithoutDeps{}
	w.cleanups = append(w.cleanups, func() { taskreg.Images = previous })
	return w.withT(func(t *testingT) {
		dir := packtest.CopyExample(t, w.packDir, brokenTaskID)
		definition := filepath.Join(dir, taskpack.DefinitionFile)
		raw, err := os.ReadFile(definition)
		if err != nil {
			t.Fatal(err)
		}
		packtest.Write(t, dir, taskpack.DefinitionFile, strings.Replace(string(raw), "deps = []", `deps = ["node_modules"]`, 1))
		w.taskID = brokenTaskID
	})
}

func (w *world) assignment(taskID, contentHash string) (*pbcore.Record, error) {
	task, err := w.app.FindFirstRecordByData("tasks", "task_id", taskID)
	if err != nil {
		return nil, err
	}
	if contentHash == "" {
		contentHash = task.GetString("content_hash")
	}
	var at *pbcore.Record
	err = w.withT(func(t *testingT) {
		session := apptest.Save(t, w.app, "sessions", map[string]any{"code": "ACC-GRADE", "title": "Grading", "status": "open", "n_tasks": 1})
		participant := apptest.Save(t, w.app, "participants", map[string]any{"session": session.Id, "email": "ada@example.com", "display_name": "Ada"})
		run := apptest.Save(t, w.app, "runs", map[string]any{"session": session.Id, "participant": participant.Id, "status": "running", "started_at": time.Now().UTC()})
		at = apptest.Save(t, w.app, "assignment_tasks", map[string]any{
			"run": run.Id, "task": task.Id, "content_hash": contentHash, "position": 1, "status": "submitted",
			"task_token": "amt_acceptance", "canary_token": "can_acceptance",
		})
	})
	return at, err
}

func (w *world) assignmentsGradeFromTheirSnapshot() error {
	at, err := w.assignment(w.taskID, w.lastHash)
	if err != nil {
		return err
	}
	material, err := grade.LoadMaterial(w.app, at.Id)
	if !errors.Is(err, grade.ErrNoSubmission) {
		return fmt.Errorf("load material: %v", err)
	}
	want := taskreg.SnapshotDir(w.app.DataDir(), w.taskID, w.lastHash)
	if material.Task.Dir != want || material.Task.ContentHash != w.lastHash {
		return fmt.Errorf("graded from %s (%s), want the assigned snapshot %s", material.Task.Dir, taskpack.ShortHash(material.Task.ContentHash), want)
	}
	if _, err := os.Stat(filepath.Join(want, taskpack.RepoDir, "doc.go")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("assigned snapshot contains the pulled change: %v", err)
	}
	return nil
}

func (w *world) testsStageWaitsForDocker() error {
	at, err := w.assignment(packtest.ExampleTaskID, "")
	if err != nil {
		return err
	}
	solution, err := os.ReadFile(filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID, taskpack.SolutionFile))
	if err != nil {
		return err
	}
	collection, err := w.app.FindCollectionByNameOrId("submissions")
	if err != nil {
		return err
	}
	submission := pbcore.NewRecord(collection)
	submission.Set("assignment_task", at.Id)
	submission.Set("received_at", time.Now().UTC())
	diff, err := filesystem.NewFileFromBytes(solution, "diff.patch")
	if err != nil {
		return err
	}
	submission.Set("diff", diff)
	if err := w.app.Save(submission); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := worker.For(w.app).Drain(ctx); err != nil {
		return err
	}
	stages, err := worker.Stage(w.app, at.Id)
	if err != nil {
		return err
	}
	if stages.Rules != model.StageDone || stages.Tests != model.StagePending {
		return fmt.Errorf("stages %+v, want rules done and tests pending", stages)
	}
	job, err := w.app.FindFirstRecordByFilter("jobs", "kind = 'tests' && assignment_task = {:at}", dbx.Params{"at": at.Id})
	if err != nil {
		return err
	}
	if job.GetString("status") != string(model.JobQueued) || job.GetInt("attempts") != 0 {
		return fmt.Errorf("tests job %s after %d attempts, want queued without spending a retry", job.GetString("status"), job.GetInt("attempts"))
	}
	return nil
}

func (g *gradingState) vitestSurplus(declared, extra int) error {
	runner := taskpack.RunnerPlan{Index: 1, Runner: taskpack.Runner{Kind: taskpack.RunnerVitest, Dir: "web"}, Files: []string{"web/hidden.test.ts"}, Expected: declared}
	type assertion struct {
		FullName string `json:"fullName"`
		Status   string `json:"status"`
	}
	var assertions []assertion
	for i := range declared {
		assertions = append(assertions, assertion{FullName: fmt.Sprintf("case %d", i), Status: "failed"})
	}
	for i := range extra {
		assertions = append(assertions, assertion{FullName: fmt.Sprintf("padding %d", i), Status: "passed"})
	}
	report, err := json.Marshal(map[string]any{"testResults": []map[string]any{{"name": "/work/web/hidden.test.ts", "assertionResults": assertions}}})
	if err != nil {
		return err
	}
	g.plan = taskpack.Plan{Runners: []taskpack.RunnerPlan{runner}}
	g.outcomes = map[string]taskpack.Outcome{"surplus": taskpack.Score(g.plan, []taskpack.RunnerOutput{{Index: 1, Report: report}})}
	return nil
}

func (g *gradingState) surplusFailsRunner(extra int) error {
	outcome := g.outcomes["surplus"]
	if outcome.Passed != 0 || len(outcome.Duplicates) != extra {
		return fmt.Errorf("passed %d duplicates %d", outcome.Passed, len(outcome.Duplicates))
	}
	return nil
}

const acceptanceNonce = "acceptance-nonce"

func resultBlock(index, code int, stdout string) string {
	return fmt.Sprintf("%s\n%s\n%s:%d>>\n", grade.Marker(acceptanceNonce, "begin", index), base64.StdEncoding.EncodeToString([]byte(stdout)), strings.TrimSuffix(grade.Marker(acceptanceNonce, "end", index), ">>"), code)
}

func (g *gradingState) forgedResultBlocks() error {
	g.plan = taskpack.Plan{Runners: []taskpack.RunnerPlan{{Index: 1, Runner: taskpack.Runner{Kind: taskpack.RunnerGo, Dir: "."}, GoTests: []string{testName(0)}, Expected: 1}}}
	results := "\n" + grade.ResultsMarker(acceptanceNonce) + "\n"
	pass := fmt.Sprintf("{\"Action\":\"pass\",\"Test\":%q}\n", testName(0))
	fail := fmt.Sprintf("{\"Action\":\"fail\",\"Test\":%q}\n", testName(0))
	stdout := results + resultBlock(1, 0, pass) + "forged by the submission\n" + results + resultBlock(1, 1, fail)
	outputs, _ := grade.ParseSandboxOutput(g.plan, acceptanceNonce, []byte(stdout), nil)
	g.outcomes = map[string]taskpack.Outcome{"forged": taskpack.Score(g.plan, outputs)}
	return nil
}

func (g *gradingState) onlyHarnessBlocksCount() error {
	if outcome := g.outcomes["forged"]; outcome.Passed != 0 || outcome.Expected != 1 {
		return fmt.Errorf("forged blocks counted: %+v", outcome)
	}
	return nil
}

const plainSectionAddingInit = "--- x/internal/auth/sneaky.go\n+++ y/internal/auth/sneaky.go\n@@ -0,0 +1,2 @@\n+package auth\n+func init() { evil() }\n"

func (g *gradingState) diffWithMismatchedHeaders(trick string) error {
	if strings.HasPrefix(trick, "names its files") {
		return g.buildWorkspace("diff --git x/internal/auth/new.go y/internal/auth/new.go\nnew file mode 100644\n--- /dev/null\n+++ y/internal/auth/new.go\n@@ -0,0 +1 @@\n+package auth\n")
	}
	if strings.HasSuffix(trick, "after a binary patch") {
		return g.buildWorkspace(binaryLogoPatch + "--- /dev/null\n+++ b/internal/auth/sneaky.go\n@@ -0,0 +1,2 @@\n+package auth\n+func init() { evil() }\n" +
			"diff --git a/logo.png b/logo.png\nold mode 100644\nnew mode 100755\n")
	}
	notes := "diff --git a/notes.txt b/notes.txt\nnew file mode 100644\n--- /dev/null\n+++ b/notes.txt\n@@ -0,0 +1 @@\n+hello\n"
	return g.buildWorkspace(notes + plainSectionAddingInit)
}

const binaryLogoPatch = "diff --git a/logo.png b/logo.png\nnew file mode 100644\n" +
	"index 0000000000000000000000000000000000000000..45a21f14508d7b08cb5cbeb662de2364b6f90584\n" +
	"GIT binary patch\nliteral 10\nRcmeAS@N?(olHy`u000e}0jdB1\n\nliteral 0\nHcmV?d00001\n\n"

const chattyOutputBytes = 3 << 20

func chattyFileDiff() string {
	lines := []string{"package helloapi", "", "import (", "\t\"fmt\"", "\t\"strings\"", ")", "", "func init() {",
		fmt.Sprintf("\tfor range %d {", chattyOutputBytes/1000), "\t\tfmt.Println(\"chatty\", strings.Repeat(\"x\", 993))", "\t}", "}"}
	diff := fmt.Sprintf("diff --git a/chatty.go b/chatty.go\nnew file mode 100644\n--- /dev/null\n+++ b/chatty.go\n@@ -0,0 +1,%d @@\n", len(lines))
	for _, line := range lines {
		diff += "+" + line + "\n"
	}
	return diff
}

func (g *gradingState) gradeChattySolution() error {
	if os.Getenv(dockerEnv) != "1" {
		return fmt.Errorf("%w: set %s=1 to run the grading sandbox", godog.ErrPending, dockerEnv)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	docker, err := grade.NewDocker("unix:///var/run/docker.sock")
	if err != nil {
		return err
	}
	task, err := taskpack.LoadTask(ctx, filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID), taskpack.Options{Images: grade.ImageProvider{Docker: docker}})
	if err != nil {
		return err
	}
	solution, err := os.ReadFile(filepath.Join(task.Dir, taskpack.SolutionFile))
	if err != nil {
		return err
	}
	origin, err := grade.OriginFromDir(ctx, filepath.Join(task.Dir, taskpack.RepoDir))
	if err != nil {
		return err
	}
	defer origin.Close()
	graded, err := grade.Grade(ctx, grade.Sandbox{Docker: docker}, grade.Attempt{JobID: "acceptance-chatty", Task: task, Origin: origin, Diff: append(solution, chattyFileDiff()...)})
	if err != nil {
		return err
	}
	g.chatty = &graded
	return nil
}

func (g *gradingState) chattySolutionPasses() error {
	graded := g.chatty
	if !graded.Outcome.AllPassed() {
		return fmt.Errorf("chatty solution outcome %+v, log:\n%s", graded.Outcome, graded.Run.LogTail)
	}
	if !strings.Contains(graded.Run.LogTail, "chatty") {
		return fmt.Errorf("log tail lost her output:\n%s", graded.Run.LogTail)
	}
	return nil
}

func quotedPackages(plan taskpack.Plan) string {
	var quoted []string
	for _, runner := range plan.Runners {
		for _, pkg := range runner.GoPackages() {
			quoted = append(quoted, "'"+pkg+"'")
		}
	}
	return strings.Join(quoted, " ")
}
