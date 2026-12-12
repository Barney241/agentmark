package cost_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/Barney241/agentmark/internal/cost"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/transcript"
)

type calibrationRun struct {
	Transcript string          `json:"transcript"`
	CostUSD    float64         `json:"cost_usd"`
	Tokens     json.RawMessage `json:"tokens"`
	Usage      struct {
		InputTokens         int64 `json:"input_tokens"`
		OutputTokens        int64 `json:"output_tokens"`
		CacheReadTokens     int64 `json:"cache_read_tokens"`
		CacheCreationTokens int64 `json:"cache_creation_tokens"`
	} `json:"usage"`
}

func TestTrialTranscriptsMatchCalibration(t *testing.T) {
	dir := os.Getenv("AGENTMARK_TASKS_DIR")
	if dir == "" {
		t.Skip("AGENTMARK_TASKS_DIR not set; point it at a pack that kept its trial transcripts")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*", "trials", "calibration.json"))
	checked := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var calibration struct {
			Runs []calibrationRun `json:"runs"`
		}
		if err := json.Unmarshal(raw, &calibration); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		taskDir := filepath.Dir(filepath.Dir(file))
		for _, run := range calibration.Runs {
			if run.Transcript == "" {
				continue
			}
			path := filepath.Join(taskDir, run.Transcript)
			if _, err := os.Stat(path); err != nil {
				continue
			}
			checked++
			session, err := transcript.ParseFile(path)
			if err != nil {
				t.Fatal(err)
			}
			trajectory, _ := transcript.Normalize([]transcript.Source{{Session: session, Match: model.MatchRootCommit}}, transcript.Options{TaskID: filepath.Base(taskDir)})
			metrics := cost.Compute(trajectory, cost.EmbeddedTable(), cost.Inputs{})
			tokens := metrics.Tokens
			written := tokens.CacheWrite5m + tokens.CacheWrite1h
			t.Logf("%s: cost %.7f (calibration %.7f) input %d/%d output %d/%d cache_read %d/%d cache_write %d/%d total %d",
				filepath.Base(taskDir), metrics.CostUSD, run.CostUSD, tokens.Input, run.Usage.InputTokens, tokens.Output, run.Usage.OutputTokens,
				tokens.CacheRead, run.Usage.CacheReadTokens, written, run.Usage.CacheCreationTokens, metrics.Context.TotalTokens)
			if math.Abs(metrics.CostUSD-run.CostUSD) > 0.01*run.CostUSD {
				t.Errorf("%s: cost %.7f differs from calibration %.7f by more than 1%%", path, metrics.CostUSD, run.CostUSD)
			}
			if tokens.Input != run.Usage.InputTokens || tokens.Output != run.Usage.OutputTokens || tokens.CacheRead != run.Usage.CacheReadTokens || written != run.Usage.CacheCreationTokens {
				t.Errorf("%s: token buckets differ from calibration usage", path)
			}
		}
	}
	if checked == 0 {
		t.Skipf("no trial transcripts found under %s", dir)
	}
}
