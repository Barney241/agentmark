package grade

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	captured := strings.Index(script, "results_1=$(grep")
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

func TestGoResultEventsSurviveOutputBeyondTheCaptureLimit(t *testing.T) {
	plan := goPlan(1)
	plan.Runners[0].GoTests = []string{"TestA", "TestB"}
	plan.Runners[0].Expected = 2
	limits := RunnerCaptureLimits(1)
	var log strings.Builder
	log.WriteString(`{"Time":"2026-12-07T10:00:00Z","Action":"start","Package":"p"}` + "\n")
	log.WriteString(`{"Time":"2026-12-07T10:00:00Z","Action":"run","Package":"p","Test":"TestA"}` + "\n")
	chatty := `{"Time":"2026-12-07T10:00:00Z","Action":"output","Package":"p","Test":"TestA","Output":"` + strings.Repeat("chatty ", 140) + `\"Action\":\"pass\"\n"}` + "\n"
	for log.Len() < 4*SandboxLogCap {
		log.WriteString(chatty)
	}
	log.WriteString(`{"Time":"2026-12-07T10:00:01Z","Action":"pass","Package":"p","Test":"TestA","Elapsed":1}` + "\n")
	log.WriteString(`{"Time":"2026-12-07T10:00:01Z","Action":"run","Package":"p","Test":"TestB"}` + "\n")
	log.WriteString(`{"Time":"2026-12-07T10:00:01Z","Action":"pass","Package":"p","Test":"TestB","Elapsed":0}` + "\n")
	log.WriteString("ok  \tp\t1.0s\n")
	log.WriteString(`{"Time":"2026-12-07T10:00:01Z","Action":"pass","Package":"p","Elapsed":1}` + "\n")
	output := filepath.Join(t.TempDir(), "out-1")
	if err := os.WriteFile(output, []byte(log.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	var script strings.Builder
	script.WriteString("code_1=0\n")
	captureRunner(&script, plan.Runners[0], output, limits)
	script.WriteString("echo\necho " + shellQuote(ResultsMarker("n0nce")) + "\n")
	emitCaptured(&script, Marker("n0nce", "begin", 1), "out_1")
	script.WriteString("echo \"" + strings.TrimSuffix(Marker("n0nce", "end", 1), ">>") + ":$code_1>>\"\n")
	emitCaptured(&script, Marker("n0nce", "results", 1), "results_1")
	script.WriteString("echo " + shellQuote(Marker("n0nce", "results-end", 1)) + "\n")
	stdout, err := exec.Command("sh", "-c", script.String()).Output()
	if err != nil {
		t.Fatal(err)
	}
	if len(stdout) > SandboxLogCap {
		t.Fatalf("harness output %d bytes exceeds the log cap %d", len(stdout), SandboxLogCap)
	}
	outputs, _ := ParseSandboxOutput(plan, "n0nce", stdout, nil)
	score := taskpack.Score(plan, outputs)
	if score.Passed != 2 || score.Expected != 2 || len(score.Duplicates) != 0 {
		t.Fatalf("score %+v", score)
	}
	if len(outputs[0].Stdout) > limits.Log+limits.Results+1 {
		t.Fatalf("captured %d bytes, limits %+v", len(outputs[0].Stdout), limits)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("runner output file still exists: %v", err)
	}
}
