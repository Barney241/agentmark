package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

func TestStartAfterSetupShowsTheServerDeadlineOfTheReadyClock(t *testing.T) {
	firstStart := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	readyAt := firstStart.Add(3 * time.Minute)
	deadline := readyAt.Add(120 * time.Minute)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/am/start/ready" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(api.StatusResponse{ServerNow: readyAt, StartedAt: readyAt, Deadline: deadline, RunStatus: "running", Tasks: []api.StatusTask{}})
	}))
	defer server.Close()
	beforeSetup := client.StartResult{
		ServerNow: firstStart,
		Run:       client.Run{StartedAt: firstStart.Add(10 * time.Minute), Deadline: firstStart.Add(130 * time.Minute), SetupMinutes: 10},
		Session:   client.Session{Code: "BRNO-7K2Q"},
	}
	var stdout, stderr bytes.Buffer
	env := &clicmd.Env{Stdout: &stdout, Stderr: &stderr}
	after, err := runSetupPhase(context.Background(), env, client.New(server.URL, "amd_token", "test"), beforeSetup, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr.String())
	}
	if !after.ServerNow.Equal(readyAt) || !after.Run.StartedAt.Equal(readyAt) || !after.Run.Deadline.Equal(deadline) {
		t.Fatalf("post-setup clock %+v, want ready %s and deadline %s", after, readyAt, deadline)
	}
	if after.Session.Code != "BRNO-7K2Q" || after.Run.SetupMinutes != 10 {
		t.Fatalf("setup dropped the start result: %+v", after)
	}
	local := time.Date(2026, 12, 8, 10, 3, 0, 0, time.FixedZone("CET", 3600))
	line := deadlineLine(local, after)
	if line != "Deadline 12:03:00 (2h00m left). Run `agentmark status` any time." {
		t.Fatalf("deadline line %q", line)
	}
}

func TestStartNeverShowsNegativeTimeLeft(t *testing.T) {
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	line := deadlineLine(now, client.StartResult{ServerNow: now, Run: client.Run{Deadline: now.Add(-5 * time.Minute)}})
	if !strings.Contains(line, "(0m00s left)") {
		t.Fatalf("expired run shows %q", line)
	}
}
