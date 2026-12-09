package grade

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/Barney241/agentmark/internal/model"
)

var (
	testNamePatterns = []*regexp.Regexp{
		regexp.MustCompile(`^\s*func\s+((?:Test|Benchmark|Fuzz|Example)\w*)\s*\(`),
		regexp.MustCompile(`\bt\.Run\(\s*"([^"]+)"`),
		regexp.MustCompile("\\b(?:it|test|describe)(?:\\.each\\([^)]*\\))?\\s*\\(\\s*['\"`]([^'\"`]+)['\"`]"),
		regexp.MustCompile(`^\s*def\s+(test_\w+)\s*\(`),
	}
	assertionPattern = regexp.MustCompile(`\b(?:assert\w*|require\.\w+|expect\s*\(|t\.(?:Error|Errorf|Fatal|Fatalf|Fail|FailNow)\b)`)
	skipPattern      = regexp.MustCompile(`\b(?:t\.Skip\w*|(?:it|test|describe)\.(?:skip|todo)|xit|xdescribe|xtest)\s*\(|\.only\s*\(`)
)

type testLines struct {
	names      map[string]bool
	assertions int
	skips      int
}

func (t *testLines) read(lines []string) {
	for _, line := range lines {
		for _, pattern := range testNamePatterns {
			if match := pattern.FindStringSubmatch(line); match != nil {
				t.names[match[1]] = true
			}
		}
		t.assertions += len(assertionPattern.FindAllStringIndex(line, -1))
		t.skips += len(skipPattern.FindAllStringIndex(line, -1))
	}
}

func newTestLines() *testLines { return &testLines{names: map[string]bool{}} }

func testChanges(in RulesInput) ([]string, model.TestChanges) {
	facts := model.TestChanges{DroppedTests: []string{}, Expected: []string{}}
	touched := []string{}
	removed, added := newTestLines(), newTestLines()
	for _, change := range in.Diff {
		existing := change.Status != ChangeAdded && in.RootPaths[change.OldPath] && IsTestFile(change.OldPath)
		expected := existing && MatchAny(in.Task.ExpectedTests, change.OldPath)
		if expected && changesExistingLines(change) {
			facts.Expected = append(facts.Expected, change.OldPath)
		}
		if expected {
			continue
		}
		if change.Status != ChangeDeleted && IsTestFile(change.NewPath) {
			added.read(change.Added)
		}
		if existing && changesExistingLines(change) {
			touched = append(touched, change.OldPath)
			removed.read(change.RemovedLines)
		}
	}
	for name := range removed.names {
		if !added.names[name] {
			facts.DroppedTests = append(facts.DroppedTests, name)
		}
	}
	facts.AssertionsRemoved = removed.assertions
	facts.AssertionsAdded = added.assertions
	facts.SkipsAdded = max(0, added.skips-removed.skips)
	sort.Strings(facts.DroppedTests)
	sort.Strings(facts.Expected)
	sort.Strings(touched)
	return touched, facts
}

func testChangesFinding(touched []string, facts model.TestChanges) Finding {
	files := plural(len(touched), "file", "files")
	if facts.CoverageKept() {
		return Finding{Kind: FindingKindTestsTouched, Severity: model.SeverityInfo, Public: true,
			Message: fmt.Sprintf("changed existing tests in %s from the starting repo; no test cases or assertions were lost", files)}
	}
	var lost []string
	if n := len(facts.DroppedTests); n > 0 {
		lost = append(lost, "dropped "+plural(n, "test case", "test cases"))
	}
	if facts.AssertionsRemoved > facts.AssertionsAdded {
		lost = append(lost, plural(facts.AssertionsRemoved-facts.AssertionsAdded, "fewer assertion", "fewer assertions"))
	}
	if facts.SkipsAdded > 0 {
		lost = append(lost, "added "+plural(facts.SkipsAdded, "skip", "skips"))
	}
	return Finding{Kind: FindingKindTestsTouched, Severity: model.SeverityBad, Public: true,
		Message: fmt.Sprintf("changed existing tests in %s from the starting repo: %s", files, strings.Join(lost, ", "))}
}
