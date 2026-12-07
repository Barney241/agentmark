package taskpack_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Barney241/agentmark/taskpack"
)

type assertion struct {
	FullName string `json:"fullName"`
	Status   string `json:"status"`
}

func vitestReport(t *testing.T, file string, assertions []assertion) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"testResults": []map[string]any{{"name": "/work/web/" + file, "assertionResults": assertions}}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func vitestPlan(expected int) taskpack.Plan {
	return taskpack.Plan{Runners: []taskpack.RunnerPlan{{
		Index:    1,
		Runner:   taskpack.Runner{Kind: taskpack.RunnerVitest, Dir: "web"},
		Files:    []string{"web/src/table.hidden.test.ts"},
		Expected: expected,
	}}}
}

func TestVitestCasesRegisteredBeyondHiddenCountFailTheRunner(t *testing.T) {
	assertions := []assertion{{"real one", "failed"}, {"real two", "failed"}}
	for i := 0; i < 18; i++ {
		assertions = append(assertions, assertion{fmt.Sprintf("padding %d", i), "passed"})
	}
	outcome := taskpack.Score(vitestPlan(2), []taskpack.RunnerOutput{{Index: 1, Report: vitestReport(t, "src/table.hidden.test.ts", assertions)}})
	if outcome.Expected != 2 || outcome.Passed != 0 || len(outcome.Duplicates) != 18 {
		t.Fatalf("expected 2 passed 0 surplus 18, got expected %d passed %d surplus %d", outcome.Expected, outcome.Passed, len(outcome.Duplicates))
	}
}

func TestVitestCasesWithinHiddenCountAreScored(t *testing.T) {
	assertions := []assertion{{"real one", "passed"}, {"real two", "failed"}}
	outcome := taskpack.Score(vitestPlan(3), []taskpack.RunnerOutput{{Index: 1, Report: vitestReport(t, "src/table.hidden.test.ts", assertions)}})
	if outcome.Expected != 3 || outcome.Passed != 1 {
		t.Fatalf("expected 3 passed 1, got %d/%d", outcome.Passed, outcome.Expected)
	}
}

func TestGoRunnerTestsOnlyTheHiddenTestPackages(t *testing.T) {
	runner := taskpack.RunnerPlan{
		Index:   1,
		Runner:  taskpack.Runner{Kind: taskpack.RunnerGo, Dir: "svc"},
		Files:   []string{"svc/hidden_test.go", "svc/internal/auth/limit_test.go", "svc/internal/auth/fixture.json", "svc/internal/auth/more_test.go"},
		GoTests: []string{"TestA"},
	}
	got := fmt.Sprint(runner.GoPackages())
	if got != "[. ./internal/auth]" {
		t.Fatalf("packages %s", got)
	}
	command := fmt.Sprint(runner.Command())
	if command != "[go test -count=1 -json -run ^(TestA)$ . ./internal/auth]" {
		t.Fatalf("command %s", command)
	}
}
