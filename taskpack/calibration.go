package taskpack

import (
	"time"

	"github.com/Barney241/agentmark/internal/model"
)

const CalibrationMaxAge = 120 * 24 * time.Hour

func CalibrationStatus(calibration *Calibration, contentHash string, now time.Time) model.CalibrationStatus {
	switch {
	case calibration == nil:
		return model.CalibrationMissing
	case calibration.ContentHash != contentHash, now.Sub(calibration.CalibratedAt) > CalibrationMaxAge:
		return model.CalibrationStale
	case calibration.Verdict.Status == string(model.CalibrationMismatch):
		return model.CalibrationMismatch
	default:
		return model.CalibrationOK
	}
}
