package scoring

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	KindGo     = "go"
	KindVitest = "vitest"
	reportDir  = ".agentmark"
	runTimeout = 15 * time.Minute
)

var (
	goTestName = regexp.MustCompile(`(?m)^func (Test\w+)\(\w+ \*testing\.T\)`)
	jsTestCall = regexp.MustCompile(`(?m)^\s*(?:it|test)\(`)
	jsTestFile = regexp.MustCompile(`\.test\.[cm]?[jt]sx?$`)
)

type Runner struct {
	Kind  string
	Dir   string
	Suite []string
}

type Executor interface {
	Run(dir string, timeout time.Duration, args ...string) (string, error)
	ReadFile(relative string) ([]byte, error)
}

type Result struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
}

type Score struct {
	Total   int      `json:"total"`
	Passed  int      `json:"passed"`
	Missing int      `json:"missing"`
	Results []Result `json:"results"`
}

func (s Score) Rate() float64 {
	if s.Total == 0 {
		return 0
	}
	return float64(s.Passed) / float64(s.Total)
}

func (s Score) Failed() []string {
	var failed []string
	for _, result := range s.Results {
		if !result.Passed {
			failed = append(failed, result.Name)
		}
	}
	return failed
}

type hiddenFile struct {
	relative string
	content  string
}

func HiddenScore(executor Executor, hiddenRoot string, runners []Runner) (Score, error) {
	files, err := readHidden(hiddenRoot)
	if err != nil {
		return Score{}, err
	}
	assigned, err := assignToRunners(files, runners)
	if err != nil {
		return Score{}, err
	}
	var total Score
	for index, runner := range runners {
		owned := assigned[index]
		if len(owned) == 0 {
			continue
		}
		var part Score
		switch runner.Kind {
		case KindGo:
			part, err = scoreGo(executor, runner, owned)
		case KindVitest:
			part, err = scoreVitest(executor, runner, owned, index)
		default:
			err = fmt.Errorf("unknown runner kind %q", runner.Kind)
		}
		if err != nil {
			return Score{}, err
		}
		total.Total += part.Total
		total.Passed += part.Passed
		total.Missing += part.Missing
		total.Results = append(total.Results, part.Results...)
	}
	return total, nil
}

func readHidden(root string) ([]hiddenFile, error) {
	var files []hiddenFile
	err := filepath.WalkDir(root, func(current string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		files = append(files, hiddenFile{relative: filepath.ToSlash(relative), content: string(content)})
		return nil
	})
	return files, err
}

func assignToRunners(files []hiddenFile, runners []Runner) (map[int][]hiddenFile, error) {
	assigned := map[int][]hiddenFile{}
	for _, file := range files {
		owner := -1
		ownerDepth := -1
		for index, runner := range runners {
			if !runner.handles(file.relative) {
				continue
			}
			depth := len(cleanDir(runner.Dir))
			if depth > ownerDepth {
				owner, ownerDepth = index, depth
			}
		}
		if owner >= 0 {
			assigned[owner] = append(assigned[owner], file)
		}
	}
	return assigned, nil
}

func cleanDir(dir string) string {
	cleaned := path.Clean(filepath.ToSlash(dir))
	if cleaned == "." {
		return ""
	}
	return cleaned
}

func (r Runner) handles(relative string) bool {
	dir := cleanDir(r.Dir)
	if dir != "" && !strings.HasPrefix(relative, dir+"/") {
		return false
	}
	switch r.Kind {
	case KindGo:
		return strings.HasSuffix(relative, "_test.go")
	case KindVitest:
		return jsTestFile.MatchString(relative)
	}
	return false
}

func (r Runner) relativeTo(relative string) string {
	dir := cleanDir(r.Dir)
	if dir == "" {
		return relative
	}
	return strings.TrimPrefix(relative, dir+"/")
}

type goEvent struct {
	Action string
	Test   string
}

func scoreGo(executor Executor, runner Runner, files []hiddenFile) (Score, error) {
	var names []string
	packages := map[string]bool{}
	for _, file := range files {
		for _, match := range goTestName.FindAllStringSubmatch(file.content, -1) {
			names = append(names, match[1])
		}
		packages["./"+path.Dir(runner.relativeTo(file.relative))] = true
	}
	if len(names) == 0 {
		return Score{}, nil
	}
	pattern := "^(" + strings.Join(names, "|") + ")$"
	args := append([]string{"go", "test", "-count=1", "-json", "-run", pattern}, slices.Sorted(maps.Keys(packages))...)
	output, _ := executor.Run(runner.Dir, runTimeout, args...)
	reports := map[string][]bool{}
	scanner := bufio.NewScanner(strings.NewReader(output))
	scanner.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	for scanner.Scan() {
		var event goEvent
		if json.Unmarshal(scanner.Bytes(), &event) != nil || event.Test == "" || strings.Contains(event.Test, "/") {
			continue
		}
		if event.Action == "pass" || event.Action == "fail" || event.Action == "skip" {
			reports[event.Test] = append(reports[event.Test], event.Action == "pass")
		}
	}
	return tally(names, reports), nil
}

type vitestReport struct {
	TestResults []struct {
		AssertionResults []struct {
			FullName string `json:"fullName"`
			Status   string `json:"status"`
		} `json:"assertionResults"`
	} `json:"testResults"`
}

func scoreVitest(executor Executor, runner Runner, files []hiddenFile, index int) (Score, error) {
	expected := 0
	var targets []string
	for _, file := range files {
		expected += len(jsTestCall.FindAllString(file.content, -1))
		targets = append(targets, runner.relativeTo(file.relative))
	}
	reportName := fmt.Sprintf("%s/vitest-%d.json", reportDir, index)
	args := append([]string{"npx", "vitest", "run", "--reporter=json", "--outputFile=" + reportName}, targets...)
	executor.Run(runner.Dir, runTimeout, args...)
	raw, err := executor.ReadFile(path.Join(cleanDir(runner.Dir), reportName))
	reports := map[string][]bool{}
	var order []string
	if err == nil && len(raw) > 0 {
		var report vitestReport
		if err := json.Unmarshal(raw, &report); err != nil {
			return Score{}, fmt.Errorf("parse vitest report: %w", err)
		}
		for _, file := range report.TestResults {
			for _, assertion := range file.AssertionResults {
				if _, seen := reports[assertion.FullName]; !seen {
					order = append(order, assertion.FullName)
				}
				reports[assertion.FullName] = append(reports[assertion.FullName], assertion.Status == "passed")
			}
		}
	}
	score := tally(order, reports)
	if expected > score.Total {
		score.Missing += expected - score.Total
		score.Total = expected
	}
	return score, nil
}

func tally(names []string, reports map[string][]bool) Score {
	var score Score
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		score.Total++
		outcomes := reports[name]
		passed := len(outcomes) == 1 && outcomes[0]
		if len(outcomes) == 0 {
			score.Missing++
		}
		if passed {
			score.Passed++
		}
		score.Results = append(score.Results, Result{Name: name, Passed: passed})
	}
	sort.SliceStable(score.Results, func(i, j int) bool { return score.Results[i].Name < score.Results[j].Name })
	return score
}
