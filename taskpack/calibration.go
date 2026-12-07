package taskpack

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/Barney241/agentmark/internal/model"
)

const (
	CalibrationMaxAge   = 120 * 24 * time.Hour
	ModelEpochLayout    = "2006-01-02"
	RunPassThreshold    = 0.8
	SetupOneShot        = "one-shot"
	SetupGuided         = "guided"
	VerdictOK           = "ok"
	VerdictMismatch     = "mismatch"
	minCalibrationRuns  = 4
	minCalibrationModel = 2
	easyRateFloor       = 0.75
	mediumRateFloor     = 0.25
	easyMinutesCeiling  = 8
	mediumMinutesMax    = 15
	minMedianMinutes    = 2
	maxMedianMinutes    = 30
)

var tierRank = map[string]int{"easy": 0, "medium": 1, "hard": 2}

func ParseModelEpoch(value string) (time.Time, bool, error) {
	if value == "" {
		return time.Time{}, false, nil
	}
	epoch, err := time.Parse(ModelEpochLayout, value)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("model_epoch %q is not a YYYY-MM-DD date", value)
	}
	return epoch, true, nil
}

func CalibrationStatus(calibration *Calibration, contentHash string, now time.Time, modelEpoch string) model.CalibrationStatus {
	epoch, hasEpoch, _ := ParseModelEpoch(modelEpoch)
	switch {
	case calibration == nil:
		return model.CalibrationMissing
	case calibration.ContentHash != contentHash, now.Sub(calibration.CalibratedAt) > CalibrationMaxAge:
		return model.CalibrationStale
	case hasEpoch && calibration.CalibratedAt.Before(epoch):
		return model.CalibrationStale
	case calibration.Verdict.Status == string(model.CalibrationMismatch):
		return model.CalibrationMismatch
	default:
		return model.CalibrationOK
	}
}

type VerdictInput struct {
	Tier            string
	Runs            []model.CalibrationRun
	ReferencePasses bool
}

func RunPasses(run model.CalibrationRun) bool { return run.PassRate >= RunPassThreshold }

func Verdict(input VerdictInput) model.CalibrationVerdict {
	oneShot, guided := splitSetups(input.Runs)
	if len(oneShot) < minCalibrationRuns || distinctModels(oneShot) < minCalibrationModel {
		return mismatch("need ≥ 4 runs from ≥ 2 models")
	}
	if !input.ReferencePasses {
		return mismatch("reference solution does not pass")
	}
	if _, ok := tierRank[input.Tier]; !ok {
		return mismatch("unknown tier " + input.Tier)
	}
	rate := passShare(oneShot)
	rateTier := PassRateTier(rate)
	if rateTier == "hard" && countPassing(guided) == 0 {
		return mismatch("hard needs a passing guided run")
	}
	minutes, timed := medianPassingMinutes(input.Runs)
	if timed && (minutes < minMedianMinutes || minutes > maxMedianMinutes) {
		return mismatch(fmt.Sprintf("median %s min outside %d–%d min", formatMinutes(minutes), minMedianMinutes, maxMedianMinutes))
	}
	if timed && tierRank[TimeTier(minutes)] > tierRank[rateTier] {
		if computed := TimeTier(minutes); computed != input.Tier {
			return mismatch(fmt.Sprintf("median %s min fits %s, not %s", formatMinutes(minutes), computed, input.Tier))
		}
	} else if rateTier != input.Tier {
		return mismatch(fmt.Sprintf("one-shot pass rate %.2f fits %s, not %s", rate, rateTier, input.Tier))
	}
	return model.CalibrationVerdict{Status: VerdictOK, Reason: fmt.Sprintf("one-shot pass rate %.2f", rate)}
}

func PassRateTier(rate float64) string {
	switch {
	case rate >= easyRateFloor:
		return "easy"
	case rate >= mediumRateFloor:
		return "medium"
	default:
		return "hard"
	}
}

func TimeTier(medianMinutes float64) string {
	switch {
	case medianMinutes < easyMinutesCeiling:
		return "easy"
	case medianMinutes <= mediumMinutesMax:
		return "medium"
	default:
		return "hard"
	}
}

func formatMinutes(minutes float64) string {
	return strconv.FormatFloat(math.Round(minutes*10)/10, 'f', -1, 64)
}

func mismatch(reason string) model.CalibrationVerdict {
	return model.CalibrationVerdict{Status: VerdictMismatch, Reason: reason}
}

func splitSetups(runs []model.CalibrationRun) (oneShot, guided []model.CalibrationRun) {
	for _, run := range runs {
		if run.Setup == SetupGuided {
			guided = append(guided, run)
		} else {
			oneShot = append(oneShot, run)
		}
	}
	return oneShot, guided
}

func distinctModels(runs []model.CalibrationRun) int {
	models := map[string]bool{}
	for _, run := range runs {
		models[run.Agent+"/"+run.Model] = true
	}
	return len(models)
}

func countPassing(runs []model.CalibrationRun) int {
	count := 0
	for _, run := range runs {
		if RunPasses(run) {
			count++
		}
	}
	return count
}

func passShare(runs []model.CalibrationRun) float64 {
	if len(runs) == 0 {
		return 0
	}
	return float64(countPassing(runs)) / float64(len(runs))
}

func medianPassingMinutes(runs []model.CalibrationRun) (float64, bool) {
	var minutes []float64
	for _, run := range runs {
		if RunPasses(run) {
			minutes = append(minutes, run.WallS/60)
		}
	}
	if len(minutes) == 0 {
		return 0, false
	}
	return Median(minutes), true
}

func Medians(runs []model.CalibrationRun) model.CalibrationMedian {
	oneShot, _ := splitSetups(runs)
	var minutes, costs, turns []float64
	for _, run := range runs {
		if RunPasses(run) {
			minutes = append(minutes, run.WallS/60)
			costs = append(costs, run.CostUSD)
			turns = append(turns, float64(run.Turns))
		}
	}
	return model.CalibrationMedian{
		Minutes:         round2(Median(minutes)),
		CostUSD:         round2(Median(costs)),
		Turns:           round2(Median(turns)),
		OneShotPassRate: round2(passShare(oneShot)),
	}
}

func Median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

func round2(value float64) float64 { return math.Round(value*100) / 100 }
