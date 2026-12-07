package model

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func roundTrip[T any](t *testing.T, in T) {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip changed value:\n in: %#v\nout: %#v", in, out)
	}
}

const trajectoryFixture = `{
  "version": 1, "parser_version": "0.1.0",
  "assignment_task_id": "at1", "task_id": "login-rate-limit", "root_commit": "abc",
  "agents": [
    {"id": "a1", "provider": "claude", "harness": "claude-code", "originator": "T3 Code",
     "kind": "main", "parent": null, "parent_link": "native", "match": "root_commit",
     "session_id": "s1", "source_sha256": "f00", "cwd": "<task>",
     "models": ["claude-sonnet-5-5"], "effort": "high", "unpriced": false, "first_ts": "t0", "last_ts": "t1"}
  ],
  "events": [
    {"seq": 1, "agent": "a1", "turn": 1, "ts": "t0", "kind": "user", "text": "fix it"},
    {"seq": 2, "agent": "a1", "turn": 1, "ts": "t0", "kind": "assistant", "text": "ok", "model": "claude-sonnet-5-5",
     "usage": {"input": 2, "cache_write_5m": 22440, "cache_write_1h": 0, "cache_read": 20496, "output": 182,
               "reasoning": 17, "speed": "standard", "service_tier": "standard"}},
    {"seq": 3, "agent": "a1", "turn": 1, "ts": "t0", "kind": "tool_call", "tool": "Write", "call_id": "t1",
     "input": {"file_path":"internal/auth/limit.go"}, "added_line_hashes": ["9f2c1a0011223344"]},
    {"seq": 4, "agent": "a1", "turn": 1, "ts": "t0", "kind": "tool_result", "call_id": "t1", "is_error": false, "text": "done"},
    {"seq": 9, "agent": "a1", "ts": "t1", "kind": "compaction"},
    {"seq": 10, "agent": "a2", "ts": "t1", "kind": "spawn", "child": "a3"},
    {"seq": 11, "agent": "a4", "ts": "t1", "kind": "assistant", "shared": true, "usage": {"input": 1, "cache_write_5m": 0, "cache_write_1h": 0, "cache_read": 0, "output": 1}}
  ]
}`

func TestTrajectoryV1RoundTrip(t *testing.T) {
	var traj Trajectory
	if err := json.Unmarshal([]byte(trajectoryFixture), &traj); err != nil {
		t.Fatal(err)
	}
	if traj.Version != TrajectoryVersion || len(traj.Events) != 7 {
		t.Fatalf("parsed %+v", traj)
	}
	if got := traj.Events[2].AddedLineHashes; len(got) != 1 || got[0] != "9f2c1a0011223344" {
		t.Fatalf("added_line_hashes = %v", got)
	}
	if traj.Agents[0].Parent != nil || !traj.Events[6].Shared || *traj.Events[3].IsError {
		t.Fatalf("pointer and flag fields lost: %+v", traj)
	}
	roundTrip(t, traj)
}

func TestRecordsRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	score := 71.5
	roundTrip(t, Session{Base: Base{ID: "s1", Created: now, Updated: now}, Code: "BRNO-7K2Q", Status: SessionOpen, NTasks: 3,
		TierMix: map[string]int{"easy": 1, "medium": 2}, TagFilter: map[string][]string{"area": {"backend"}},
		Tracks: []Track{{Key: "fe", Area: []string{"frontend"}}}, Interrupts: []ScheduledInterrupt{{TaskID: "t", AfterMin: 10}},
		ClosesAt: &now, RetentionDays: 30})
	roundTrip(t, Task{TaskID: "hello-api", Stack: []string{"go"}, Runners: []Runner{{Kind: "go", Dir: "."}},
		Source: &Source{Repo: "r", Commit: "c", License: "MIT"}, CalibrationStatus: CalibrationMissing})
	roundTrip(t, Result{AssignmentTask: "at1", Stage: Stages{Rules: StageDone, Tests: StagePending},
		Tests:  &TestResults{Passed: 1, Total: 2, Cases: []CaseResult{{Name: "TestA", Passed: true}}, BuildOK: true},
		Canary: &CanaryResult{Outcome: "ignored", Evidence: []string{}}, Scores: &Scores{Total: 71.5, Penalties: []Penalty{{Kind: "scope_creep", Points: -5}}},
		Override: &Override{Total: 80, Reason: "manual review", Actor: "Ops", At: now}, Badges: []string{"test_tamper"}})
	roundTrip(t, BoardRow{Session: "s1", Tasks: []BoardTask{{TaskID: "t", Status: "graded", Score: &score}}, Badges: []string{}})
	roundTrip(t, Flag{AssignmentTask: "at1", Kind: FlagInjection, Status: FlagSuspected, Refs: []string{"a1#3"}, Evidence: []string{"x"}, DismissedAt: &now})
	roundTrip(t, Job{Kind: JobTests, Status: JobQueued, RunAfter: now})
}
