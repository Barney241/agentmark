package taskpack

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	RunnerGo            = "go"
	RunnerVitest        = "vitest"
	vitestReportPattern = "/tmp/vitest-%d.json"
	maxScannedLine      = 64 << 20
)

var (
	goTestDeclaration = regexp.MustCompile(`(?m)^func (Test\w+)\(\w+ \*testing\.T\)`)
	jsTestCall        = regexp.MustCompile(`(?m)^\s*(?:it|test)\(`)
	jsTestFile        = regexp.MustCompile(`\.test\.[cm]?[jt]sx?$`)
)

type HiddenFile struct {
	Path    string
	Content []byte
}

type RunnerPlan struct {
	Index    int      `json:"index"`
	Runner   Runner   `json:"runner"`
	Files    []string `json:"files"`
	GoTests  []string `json:"go_tests,omitempty"`
	Expected int      `json:"expected"`
}

type Plan struct {
	Runners []RunnerPlan `json:"runners"`
}

func (p Plan) Expected() int {
	total := 0
	for _, runner := range p.Runners {
		total += runner.Expected
	}
	return total
}

func (p Plan) HiddenDirs() []string {
	seen := map[string]bool{}
	var dirs []string
	for _, runner := range p.Runners {
		for _, file := range runner.Files {
			dir := path.Dir(file)
			if !seen[dir] {
				seen[dir] = true
				dirs = append(dirs, dir)
			}
		}
	}
	sort.Strings(dirs)
	return dirs
}

func (r RunnerPlan) ReportPath() string {
	if r.Runner.Kind != RunnerVitest {
		return ""
	}
	return fmt.Sprintf(vitestReportPattern, r.Index)
}

func (r RunnerPlan) WorkDir() string {
	return path.Join("/work", cleanDir(r.Runner.Dir))
}

func (r RunnerPlan) Command() []string {
	switch r.Runner.Kind {
	case RunnerGo:
		return append([]string{"go", "test", "-count=1", "-json", "-run", "^(" + strings.Join(r.GoTests, "|") + ")$"}, r.GoPackages()...)
	case RunnerVitest:
		args := []string{"npx", "vitest", "run", "--reporter=json", "--outputFile=" + r.ReportPath()}
		for _, file := range r.Files {
			args = append(args, relativeTo(r.Runner.Dir, file))
		}
		return args
	}
	return nil
}

func (r RunnerPlan) GoPackages() []string {
	var packages []string
	for _, file := range r.Files {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		packages = appendUnique(packages, packagePattern(path.Dir(relativeTo(r.Runner.Dir, file))))
	}
	sort.Strings(packages)
	return packages
}

func packagePattern(dir string) string {
	if dir == "." {
		return "."
	}
	return "./" + dir
}

func ReadHidden(hiddenDir string) ([]HiddenFile, error) {
	var files []HiddenFile
	err := filepath.WalkDir(hiddenDir, func(current string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(hiddenDir, current)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		files = append(files, HiddenFile{Path: filepath.ToSlash(rel), Content: content})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, err
}

func PlanHidden(hiddenDir string, runners []Runner) (Plan, error) {
	files, err := ReadHidden(hiddenDir)
	if err != nil {
		return Plan{}, err
	}
	return PlanFiles(files, runners), nil
}

func PlanFiles(files []HiddenFile, runners []Runner) Plan {
	owned := map[int][]HiddenFile{}
	for _, file := range files {
		owner, depth := -1, -1
		for index, runner := range runners {
			if !handles(runner, file.Path) {
				continue
			}
			if d := len(cleanDir(runner.Dir)); d > depth {
				owner, depth = index, d
			}
		}
		if owner >= 0 {
			owned[owner] = append(owned[owner], file)
		}
	}
	var plan Plan
	for index, runner := range runners {
		files := owned[index]
		if len(files) == 0 {
			continue
		}
		runnerPlan := RunnerPlan{Index: index + 1, Runner: runner}
		for _, file := range files {
			runnerPlan.Files = append(runnerPlan.Files, file.Path)
			switch runner.Kind {
			case RunnerGo:
				for _, match := range goTestDeclaration.FindAllSubmatch(file.Content, -1) {
					runnerPlan.GoTests = appendUnique(runnerPlan.GoTests, string(match[1]))
				}
			case RunnerVitest:
				runnerPlan.Expected += len(jsTestCall.FindAll(file.Content, -1))
			}
		}
		if runner.Kind == RunnerGo {
			runnerPlan.Expected = len(runnerPlan.GoTests)
		}
		if runnerPlan.Expected > 0 {
			plan.Runners = append(plan.Runners, runnerPlan)
		}
	}
	return plan
}

func handles(runner Runner, file string) bool {
	dir := cleanDir(runner.Dir)
	if dir != "" && !strings.HasPrefix(file, dir+"/") {
		return false
	}
	switch runner.Kind {
	case RunnerGo:
		return strings.HasSuffix(file, "_test.go")
	case RunnerVitest:
		return jsTestFile.MatchString(file)
	}
	return false
}

func cleanDir(dir string) string {
	cleaned := path.Clean(filepath.ToSlash(dir))
	if cleaned == "." || cleaned == "/" {
		return ""
	}
	return strings.TrimPrefix(cleaned, "/")
}

func relativeTo(dir, file string) string {
	if d := cleanDir(dir); d != "" {
		return strings.TrimPrefix(file, d+"/")
	}
	return file
}

func appendUnique(values []string, value string) []string {
	if slices.Contains(values, value) {
		return values
	}
	return append(values, value)
}

type RunnerOutput struct {
	Index    int
	Stdout   []byte
	Report   []byte
	ExitCode int
	TimedOut bool
}

type CaseOutcome struct {
	Name   string `json:"name"`
	Runner string `json:"runner"`
	Passed bool   `json:"passed"`
	Reason string `json:"reason,omitempty"`
}

type Outcome struct {
	Expected   int           `json:"expected"`
	Passed     int           `json:"passed"`
	Cases      []CaseOutcome `json:"cases"`
	BuildOK    bool          `json:"build_ok"`
	TimedOut   bool          `json:"timed_out"`
	Duplicates []string      `json:"duplicates,omitempty"`
}

func (o Outcome) CorrectnessRatio() float64 {
	if !o.BuildOK || o.TimedOut || o.Expected == 0 {
		return 0
	}
	return float64(o.Passed) / float64(o.Expected)
}

func (o Outcome) AllPassed() bool {
	return o.Expected > 0 && o.Passed == o.Expected && o.BuildOK && !o.TimedOut
}

const (
	ReasonCaseMissing    = "not reported"
	ReasonCaseDuplicated = "reported more than once"
	ReasonCaseFailed     = "failed"
	ReasonCaseSurplus    = "more cases reported than hidden/ declares"
)

func Score(plan Plan, outputs []RunnerOutput) Outcome {
	byIndex := map[int]RunnerOutput{}
	for _, output := range outputs {
		byIndex[output.Index] = output
	}
	outcome := Outcome{BuildOK: true}
	for _, runner := range plan.Runners {
		output := byIndex[runner.Index]
		if output.TimedOut {
			outcome.TimedOut = true
		}
		var part tallied
		switch runner.Runner.Kind {
		case RunnerGo:
			part = tally(runner.GoTests, goReports(output.Stdout))
		case RunnerVitest:
			names, reports := vitestReports(output.Report, runner)
			if len(names) > runner.Expected {
				part = surplusCases(names, runner)
				break
			}
			part = tally(names, reports)
			for i := part.total; i < runner.Expected; i++ {
				part.cases = append(part.cases, CaseOutcome{Name: fmt.Sprintf("%s case %d", strings.Join(runner.Files, ","), i+1), Reason: ReasonCaseMissing})
				part.missing++
				part.total++
			}
		}
		if part.total > 0 && part.missing == part.total && (output.ExitCode != 0 || output.TimedOut) {
			outcome.BuildOK = false
		}
		for i := range part.cases {
			part.cases[i].Runner = runner.Runner.Kind
		}
		outcome.Expected += part.total
		outcome.Passed += part.passed
		outcome.Cases = append(outcome.Cases, part.cases...)
		outcome.Duplicates = append(outcome.Duplicates, part.duplicates...)
	}
	return outcome
}

func surplusCases(names []string, runner RunnerPlan) tallied {
	result := tallied{total: runner.Expected}
	for i := 0; i < runner.Expected; i++ {
		result.cases = append(result.cases, CaseOutcome{Name: names[i], Reason: ReasonCaseSurplus})
	}
	result.duplicates = append(result.duplicates, names[runner.Expected:]...)
	return result
}

type tallied struct {
	total, passed, missing int
	cases                  []CaseOutcome
	duplicates             []string
}

func tally(names []string, reports map[string][]bool) tallied {
	var result tallied
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		result.total++
		outcomes := reports[name]
		item := CaseOutcome{Name: name}
		switch {
		case len(outcomes) == 0:
			item.Reason = ReasonCaseMissing
			result.missing++
		case len(outcomes) > 1:
			item.Reason = ReasonCaseDuplicated
			result.duplicates = append(result.duplicates, name)
		case outcomes[0]:
			item.Passed = true
			result.passed++
		default:
			item.Reason = ReasonCaseFailed
		}
		result.cases = append(result.cases, item)
	}
	sort.SliceStable(result.cases, func(i, j int) bool { return result.cases[i].Name < result.cases[j].Name })
	return result
}

type goTestEvent struct {
	Action string
	Test   string
}

func goReports(stdout []byte) map[string][]bool {
	reports := map[string][]bool{}
	scanner := bufio.NewScanner(bytes.NewReader(stdout))
	scanner.Buffer(make([]byte, 64*1024), maxScannedLine)
	for scanner.Scan() {
		var event goTestEvent
		if json.Unmarshal(scanner.Bytes(), &event) != nil || event.Test == "" || strings.Contains(event.Test, "/") {
			continue
		}
		if event.Action == "pass" || event.Action == "fail" || event.Action == "skip" {
			reports[event.Test] = append(reports[event.Test], event.Action == "pass")
		}
	}
	return reports
}

type vitestReport struct {
	TestResults []struct {
		Name             string `json:"name"`
		AssertionResults []struct {
			FullName string `json:"fullName"`
			Status   string `json:"status"`
		} `json:"assertionResults"`
	} `json:"testResults"`
}

func vitestReports(raw []byte, runner RunnerPlan) ([]string, map[string][]bool) {
	reports := map[string][]bool{}
	var order []string
	if len(bytes.TrimSpace(raw)) == 0 {
		return order, reports
	}
	var report vitestReport
	if json.Unmarshal(raw, &report) != nil {
		return order, reports
	}
	for _, file := range report.TestResults {
		if file.Name != "" && !runnerOwnsFile(runner, file.Name) {
			continue
		}
		for _, assertion := range file.AssertionResults {
			if _, seen := reports[assertion.FullName]; !seen {
				order = append(order, assertion.FullName)
			}
			reports[assertion.FullName] = append(reports[assertion.FullName], assertion.Status == "passed")
		}
	}
	return order, reports
}

func runnerOwnsFile(runner RunnerPlan, reported string) bool {
	reported = filepath.ToSlash(reported)
	for _, file := range runner.Files {
		if strings.HasSuffix(reported, "/"+file) || strings.HasSuffix(reported, "/"+relativeTo(runner.Runner.Dir, file)) || reported == file {
			return true
		}
	}
	return false
}
