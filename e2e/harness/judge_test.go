package harness

import (
	"testing"

	"github.com/Barney241/agentmark/e2e/fakeanthropic"
)

func TestARetriedJudgeCallThatLaterSucceedsIsNotAFailure(t *testing.T) {
	calls := []fakeanthropic.Call{
		{Task: "a", Kind: "quality", Status: 529},
		{Task: "a", Kind: "quality", Status: 200},
		{Task: "b", Kind: "quality", Status: 500},
		{Task: "a", Kind: "process", Status: 200},
		{Task: "a", Kind: "process", Status: 429},
	}
	failed, retried := unrecovered(calls)
	if failed != 2 || retried != 1 {
		t.Fatalf("failed %d retried %d, want 2 and 1", failed, retried)
	}
}
