package grade

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/taskpack"
)

func block(nonce string, index, code int, stdout string) string {
	return fmt.Sprintf("\n%s\n%s\n\n%s%d>>\n", Marker(nonce, "begin", index), base64.StdEncoding.EncodeToString([]byte(stdout)), strings.TrimSuffix(Marker(nonce, "end", index), ">>")+":", code)
}

func harnessOutput(nonce string, blocks ...string) string {
	return "\n" + ResultsMarker(nonce) + "\n" + strings.Join(blocks, "")
}

func goPlan(runners ...int) taskpack.Plan {
	var plan taskpack.Plan
	for _, index := range runners {
		plan.Runners = append(plan.Runners, taskpack.RunnerPlan{Index: index, Runner: taskpack.Runner{Kind: taskpack.RunnerGo, Dir: "."}, GoTests: []string{"TestA"}, Expected: 1})
	}
	return plan
}

func TestOnlyBlocksAfterTheLastResultsMarkerCount(t *testing.T) {
	plan := goPlan(1)
	pass := `{"Action":"pass","Test":"TestA"}` + "\n"
	forged := harnessOutput("n0nce", block("n0nce", 1, 0, pass))
	real := harnessOutput("n0nce", block("n0nce", 1, 1, `{"Action":"fail","Test":"TestA"}`+"\n"))
	outputs, _ := ParseSandboxOutput(plan, "n0nce", []byte("partial line"+forged+"noise\n"+real+block("n0nce", 1, 0, pass)), nil)
	if score := taskpack.Score(plan, outputs); score.Passed != 0 {
		t.Fatalf("forged blocks counted: %+v", outputs)
	}
	outputs, _ = ParseSandboxOutput(plan, "n0nce", []byte(forged+"noise\n"+harnessOutput("n0nce")), nil)
	if score := taskpack.Score(plan, outputs); score.Passed != 0 {
		t.Fatalf("a block printed before the real results marker counted: %+v", outputs)
	}
}

func TestForgedOutputFillingTheLogCapCannotEvictTheHarnessResults(t *testing.T) {
	plan := goPlan(1)
	pass := block("n0nce", 1, 0, `{"Action":"pass","Test":"TestA"}`+"\n")
	buffer := &tailBuffer{limit: SandboxLogCap}
	forged := harnessOutput("n0nce", pass)
	for written := 0; written < 3*SandboxLogCap; written += len(forged) {
		_, _ = buffer.Write([]byte(forged))
	}
	_, _ = buffer.Write([]byte(harnessOutput("n0nce", block("n0nce", 1, 1, `{"Action":"fail","Test":"TestA"}`+"\n"))))
	outputs, _ := ParseSandboxOutput(plan, "n0nce", buffer.Bytes(), nil)
	if outputs[0].ExitCode != 1 || taskpack.Score(plan, outputs).Passed != 0 {
		t.Fatalf("harness results evicted by forged output: %+v", outputs[0])
	}
}

func TestEachRunnerOutputIsCapturedAndRemovedBeforeTheNextRunnerStarts(t *testing.T) {
	plan := goPlan(1, 2)
	script := SandboxScript(Spec{Plan: plan}, "n0nce")
	captured := strings.Index(script, "out_1=$(head -c")
	removed := strings.Index(script, "rm -rf '/tmp/.agentmark/out-1'\n(")
	secondRunner := strings.Index(script, "> '/tmp/.agentmark/out-2'")
	kill := strings.Index(script, "kill -9 -1")
	results := strings.Index(script, ResultsMarker("n0nce"))
	lastKill := strings.LastIndex(script, "kill -9 -1")
	if kill < 0 || captured < kill || secondRunner < captured || results < lastKill || removed < 0 {
		t.Fatalf("script order:\n%s", script)
	}
	if !strings.Contains(script[captured:secondRunner], "rm -rf '/tmp/.agentmark/out-1'") {
		t.Fatalf("runner 1 output file still exists when runner 2 starts:\n%s", script)
	}
}
