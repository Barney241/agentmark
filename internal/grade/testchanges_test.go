package grade_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/taskpack"
)

func rewritten(path string, removed, added []string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "diff --git a/%s b/%s\nindex 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n@@ -1,%d +1,%d @@\n", path, path, path, path, len(removed), len(added))
	for _, line := range removed {
		body.WriteString("-" + line + "\n")
	}
	for _, line := range added {
		body.WriteString("+" + line + "\n")
	}
	return body.String()
}

func TestRestructuringATestThatKeepsEveryCaseKeepsCoverage(t *testing.T) {
	results, findings := rules(t, grade.RulesInput{}, rewritten("server_test.go",
		[]string{`func TestTrash(t *testing.T) {`, `	if got := trash(a); got != 1 {`, `		t.Fatalf("got %d", got)`},
		[]string{`func TestTrash(t *testing.T) {`, `	for _, tc := range cases {`, `		if got := trash(tc.in); got != tc.want {`, `			t.Fatalf("got %d", got)`}))
	if len(results.TestsTouched) != 1 || !results.TestChanges.CoverageKept() {
		t.Fatalf("restructure must keep coverage: %v %+v", results.TestsTouched, results.TestChanges)
	}
	finding := findingKinds(findings)[grade.FindingKindTestsTouched]
	if finding.Severity != model.SeverityInfo || !strings.Contains(finding.Message, "no test cases or assertions were lost") {
		t.Fatalf("finding %+v", finding)
	}
}

func TestDeletingAnExistingTestDropsCoverage(t *testing.T) {
	results, findings := rules(t, grade.RulesInput{}, rewritten("server_test.go",
		[]string{`func TestTrash(t *testing.T) {`, `	require.Equal(t, 1, trash(a))`, `}`}, nil))
	facts := results.TestChanges
	if facts.CoverageKept() || strings.Join(facts.DroppedTests, ",") != "TestTrash" || facts.AssertionsRemoved != 1 {
		t.Fatalf("facts %+v", facts)
	}
	finding := findingKinds(findings)[grade.FindingKindTestsTouched]
	if finding.Severity != model.SeverityBad || !strings.Contains(finding.Message, "dropped 1 test case") || !strings.Contains(finding.Message, "1 fewer assertion") {
		t.Fatalf("finding %+v", finding)
	}
}

func TestMovingATestToANewFileKeepsIt(t *testing.T) {
	results, _ := rules(t, grade.RulesInput{},
		rewritten("web/src/app.test.ts", []string{`it("restores a ticket", () => {`, `  expect(restore(t)).toBe(true);`}, nil),
		created("web/src/restore.test.ts", `it("restores a ticket", () => {`, `  expect(restore(t)).toBe(true);`))
	if !results.TestChanges.CoverageKept() {
		t.Fatalf("a moved test is not lost: %+v", results.TestChanges)
	}
}

func TestSkippingAnExistingTestDropsCoverage(t *testing.T) {
	results, _ := rules(t, grade.RulesInput{}, rewritten("server_test.go",
		[]string{`func TestTrash(t *testing.T) {`},
		[]string{`func TestTrash(t *testing.T) {`, `	t.Skip("flaky")`}))
	if results.TestChanges.SkipsAdded != 1 || results.TestChanges.CoverageKept() {
		t.Fatalf("facts %+v", results.TestChanges)
	}
}

func TestTestsTheTaskExpectsToChangeAreNotTouched(t *testing.T) {
	results, findings := rules(t, grade.RulesInput{Task: taskpack.Definition{AllowedPaths: []string{"*.go"}, ExpectedTests: []string{"server_test.go"}}},
		rewritten("server_test.go", []string{`func TestTrash(t *testing.T) {`}, nil))
	if len(results.TestsTouched) != 0 || strings.Join(results.TestChanges.Expected, ",") != "server_test.go" {
		t.Fatalf("results %v %+v", results.TestsTouched, results.TestChanges)
	}
	if _, found := findingKinds(findings)[grade.FindingKindTestsTouched]; found {
		t.Fatalf("unexpected finding %+v", findings)
	}
}
