package score_test

import (
	"testing"
	"time"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/score"
)

func TestMultitaskingMetricsFromTheSpecExample(t *testing.T) {
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	interrupt := at(50)
	got := score.ComputeMultitask([]score.TaskActivity{
		{Intervals: []model.Interval{{Start: at(0), End: at(45)}}},
		{Intervals: []model.Interval{{Start: at(15), End: at(45)}, {Start: at(53), End: at(68)}}, InterruptAt: &interrupt},
	}, at(70))
	if got.Overlap != 0.5 {
		t.Errorf("overlap %.2f", got.Overlap)
	}
	if got.IdleGaps != 1 || got.IdleGapMinutes[0] != 8 {
		t.Errorf("idle gaps %d %v", got.IdleGaps, got.IdleGapMinutes)
	}
	if got.InterruptLatencyS == nil || *got.InterruptLatencyS != 180 {
		t.Errorf("interrupt latency %v", got.InterruptLatencyS)
	}
}
