package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Barney241/agentmark/tasks/internal/registry"
)

const scoringNote = "hidden/ overlaid on the agent's final repo with protected paths restored; pass_rate = hidden cases reported exactly once and passing / total hidden cases; a run passes at pass_rate >= 0.8; medians.minutes is the median wall time of passing one-shot runs (all one-shot runs when none pass)"

var calibrationLock sync.Mutex

func appendRun(task registry.Task, run registry.TrialRun) error {
	calibrationLock.Lock()
	defer calibrationLock.Unlock()
	record, err := task.LoadCalibration()
	if err != nil {
		return err
	}
	record.Runs = append(record.Runs, run)
	return saveCalibration(task, record)
}

func recordSeatFailure(task registry.Task, agent agentSpec, setup, reason string) error {
	calibrationLock.Lock()
	defer calibrationLock.Unlock()
	record, err := task.LoadCalibration()
	if err != nil {
		return err
	}
	record.SeatFailures = append(record.SeatFailures, registry.SeatFailure{
		Agent:  agent.agentName(),
		Model:  firstNonEmpty(agent.Model, "default"),
		Setup:  setup,
		At:     time.Now().UTC().Truncate(time.Second),
		Reason: reason,
	})
	return saveCalibration(task, record)
}

func saveCalibration(task registry.Task, record registry.Calibration) error {
	hash, err := registry.ContentHash(task.Dir)
	if err != nil {
		return err
	}
	summary := registry.Summarize(task.Tier, record.Runs)
	record.TaskID = task.ID
	record.Tier = task.Tier
	record.ContentHash = hash
	record.Scoring = scoringNote
	record.CalibratedAt = summary.CalibratedAt
	record.Medians = summary.Medians
	record.GuidedMedians = summary.GuidedMedians
	record.MeasuredTier = summary.MeasuredTier
	record.Verdict = summary.Verdict
	record.TotalCostUSD = summary.TotalCostUSD
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	path := task.CalibrationPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(encoded, '\n'), 0o644)
}
