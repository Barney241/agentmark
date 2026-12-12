package registry

import (
	"strings"
	"testing"
)

func TestDecodeCalibrationRejectsLegacyShape(t *testing.T) {
	legacy := `{"task": "x", "tier": "easy", "content_hash": "h",
 "runs": [{"id": "r1", "agent": "claude", "model": "sonnet", "effort": "default", "setup": "claude -p ...",
           "pass_rate": 1, "wall_s": 76.82, "turns": 7, "tokens": 213030, "cost_usd": 0.25, "transcript": ""}],
 "medians": {"runs": 4, "pass_rate": 1}, "verdict": "too_easy", "verdict_reason": "..."}`
	if _, err := DecodeCalibration([]byte(legacy)); err == nil {
		t.Fatal("legacy calibration shape decoded without error")
	}
}

func TestDecodeCalibrationReportsMissingKeys(t *testing.T) {
	partial := `{"task_id": "x", "tier": "easy", "content_hash": "h", "runs": [{"id": "r1", "agent": "codex", "setup": "one-shot",
 "pass_rate": 0.5, "wall_s": 600, "turns": 3, "tokens": {"input": 1, "output": 2}, "cost_usd": null}],
 "medians": {"minutes": 10}, "verdict": {"status": "ok"}}`
	_, err := DecodeCalibration([]byte(partial))
	if err == nil {
		t.Fatal("partial calibration decoded without error")
	}
	for _, want := range []string{`"calibrated_at"`, `runs[0]: missing "model"`, `runs[0].tokens: missing "cache_write"`, `medians: missing "one_shot_pass_rate"`, `verdict: missing "reason"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestVerdictNeedsRunsOverTwoModels(t *testing.T) {
	runs := make([]TrialRun, 4)
	for index := range runs {
		runs[index] = TrialRun{ID: "r", Agent: AgentClaudeCode, Model: "claude-sonnet-5-5", Setup: SetupOneShot, PassRate: 1, WallS: 600}
	}
	if got := Summarize("easy", runs).Verdict; got.Status != VerdictMismatch || !strings.Contains(got.Reason, "2 models") {
		t.Fatalf("verdict %+v, want mismatch for a single model", got)
	}
	runs[3].Model = "claude-opus-5-5"
	runs[2].PassRate, runs[3].PassRate = 0.5, 0.79
	summary := Summarize("medium", runs)
	if summary.Verdict.Status != VerdictOK || summary.MeasuredTier != "medium" || summary.Medians.OneShotPassRate != 0.5 || summary.Medians.Minutes != 10 {
		t.Fatalf("summary %+v, want ok medium with half the runs passing over 10 minutes", summary)
	}
}

func TestVerdictWallWindow(t *testing.T) {
	runs := []TrialRun{
		{Model: "a", Setup: SetupOneShot, PassRate: 1, WallS: 90},
		{Model: "a", Setup: SetupOneShot, PassRate: 1, WallS: 90},
		{Model: "b", Setup: SetupOneShot, PassRate: 1, WallS: 95},
		{Model: "b", Setup: SetupOneShot, PassRate: 1, WallS: 95},
	}
	if got := Summarize("easy", runs).Verdict; got.Status != VerdictMismatch || !strings.Contains(got.Reason, "outside 2-30 min") {
		t.Fatalf("verdict %+v, want mismatch under two minutes", got)
	}
}

func TestMeasuredTierIsTheHarderOfPassRateAndTime(t *testing.T) {
	oneShot := func(passRates []float64, wallS int) []TrialRun {
		runs := make([]TrialRun, len(passRates))
		for index, rate := range passRates {
			model := "claude-sonnet-5-5"
			if index == len(passRates)-1 {
				model = "claude-opus-5-5"
			}
			runs[index] = TrialRun{ID: "r", Agent: AgentClaudeCode, Model: model, Setup: SetupOneShot, PassRate: rate, WallS: wallS}
		}
		return runs
	}
	cases := []struct {
		name     string
		runs     []TrialRun
		measured string
	}{
		{"all pass in 5.7 minutes", oneShot([]float64{1, 1, 1, 1}, 342), "easy"},
		{"all pass in 10.3 minutes", oneShot([]float64{1, 1, 1, 1}, 618), "medium"},
		{"all pass in exactly 15 minutes", oneShot([]float64{1, 1, 1, 1}, 900), "medium"},
		{"all pass in 20 minutes", oneShot([]float64{1, 1, 1, 1}, 1200), "hard"},
		{"half pass in 5 minutes", oneShot([]float64{1, 1, 0, 0}, 300), "medium"},
		{"one in five pass in 9 minutes", oneShot([]float64{1, 0, 0, 0, 0}, 540), "hard"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			summary := Summarize(test.measured, test.runs)
			if summary.MeasuredTier != test.measured || summary.Verdict.Status != VerdictOK {
				t.Fatalf("summary %+v, want ok %s", summary, test.measured)
			}
			other := "easy"
			if test.measured == "easy" {
				other = "hard"
			}
			if got := Summarize(other, test.runs).Verdict; got.Status != VerdictMismatch {
				t.Fatalf("declared %s: verdict %+v, want mismatch", other, got)
			}
		})
	}
}
