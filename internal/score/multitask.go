package score

import (
	"sort"
	"time"

	"github.com/Barney241/agentmark/internal/model"
)

const IdleGapThreshold = 5 * time.Minute

type Multitask struct {
	Overlap           float64   `json:"overlap"`
	IdleGaps          int       `json:"idle_gaps"`
	IdleGapMinutes    []float64 `json:"idle_gap_minutes"`
	InterruptLatencyS *float64  `json:"interrupt_latency_s"`
}

type TaskActivity struct {
	Intervals   []model.Interval
	InterruptAt *time.Time
}

type boundary struct {
	at    time.Time
	delta int
}

func ComputeMultitask(tasks []TaskActivity, lastSubmission time.Time) Multitask {
	result := Multitask{IdleGapMinutes: []float64{}}
	var points []boundary
	for _, task := range tasks {
		for _, interval := range task.Intervals {
			if interval.End.After(interval.Start) {
				points = append(points, boundary{interval.Start, 1}, boundary{interval.End, -1})
			}
		}
	}
	sort.Slice(points, func(i, j int) bool {
		if points[i].at.Equal(points[j].at) {
			return points[i].delta < points[j].delta
		}
		return points[i].at.Before(points[j].at)
	})
	var active, overlap time.Duration
	var idleStart time.Time
	depth := 0
	var previous time.Time
	for _, point := range points {
		if depth > 0 {
			span := point.at.Sub(previous)
			active += span
			if depth >= 2 {
				overlap += span
			}
		}
		if depth == 0 && !idleStart.IsZero() {
			gapEnd := point.at
			if !lastSubmission.IsZero() && gapEnd.After(lastSubmission) {
				gapEnd = lastSubmission
			}
			if gap := gapEnd.Sub(idleStart); gap > IdleGapThreshold {
				result.IdleGaps++
				result.IdleGapMinutes = append(result.IdleGapMinutes, round2(gap.Minutes()))
			}
		}
		depth += point.delta
		if depth == 0 {
			idleStart = point.at
		}
		previous = point.at
	}
	if active > 0 {
		result.Overlap = round2(float64(overlap) / float64(active))
	}
	result.InterruptLatencyS = interruptLatency(tasks)
	return result
}

func interruptLatency(tasks []TaskActivity) *float64 {
	for _, task := range tasks {
		if task.InterruptAt == nil {
			continue
		}
		var first *time.Time
		for _, interval := range task.Intervals {
			start := interval.Start
			if interval.End.After(*task.InterruptAt) && start.Before(*task.InterruptAt) {
				start = *task.InterruptAt
			}
			if start.Before(*task.InterruptAt) {
				continue
			}
			if first == nil || start.Before(*first) {
				first = &start
			}
		}
		if first != nil {
			latency := first.Sub(*task.InterruptAt).Seconds()
			return &latency
		}
	}
	return nil
}

func round2(value float64) float64 {
	return float64(int64(value*100+0.5)) / 100
}
