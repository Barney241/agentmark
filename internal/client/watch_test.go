package client_test

import (
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/model"
)

func watchTrajectory() *model.Trajectory {
	return &model.Trajectory{
		Agents: []model.Agent{
			{ID: "a1", Provider: "claude", SessionID: "main"},
			{ID: "a2", Provider: "claude", SessionID: "sub"},
		},
		Events: []model.Event{
			{Seq: 4, Agent: "a2", Kind: model.EventAssistant, Text: "sub 1"},
			{Seq: 1, Agent: "a1", Kind: model.EventUser, Text: "main 1"},
			{Seq: 2, Agent: "a1", Kind: model.EventAssistant, Text: "main 2"},
			{Seq: 5, Agent: "a2", Kind: model.EventAssistant, Text: "sub 2"},
			{Seq: 3, Agent: "a1", Kind: model.EventAssistant, Text: "main 3"},
			{Seq: 6, Agent: "a9", Kind: model.EventAssistant, Text: "unknown agent"},
		},
	}
}

func texts(events []model.Event) string {
	out := make([]string, 0, len(events))
	for _, event := range events {
		out = append(out, event.Text)
	}
	return strings.Join(out, ",")
}

func TestPendingDeltaSkipsWhatTheCursorCovers(t *testing.T) {
	cursor := map[string]int64{"claude:main": 2, "claude:sub": 1}
	delta := client.PendingDelta(watchTrajectory(), cursor, client.DefaultDeltaBytes)
	if got := texts(delta.Events); got != "main 3,sub 2" {
		t.Fatalf("events = %s", got)
	}
	if delta.Cursor["claude:main"] != 2 || len(delta.Agents) != 2 || delta.ParserVersion == "" {
		t.Fatalf("delta = %+v", delta)
	}
	delta.Cursor["claude:main"] = 99
	if cursor["claude:main"] != 2 {
		t.Fatal("PendingDelta shares the caller's cursor map")
	}
	if empty := client.PendingDelta(watchTrajectory(), map[string]int64{"claude:main": 3, "claude:sub": 2}, client.DefaultDeltaBytes); len(empty.Events) != 0 {
		t.Fatalf("nothing new: %s", texts(empty.Events))
	}
}

func TestPendingDeltaCapsSizeOnAPrefix(t *testing.T) {
	trajectory := watchTrajectory()
	for i := range trajectory.Events {
		trajectory.Events[i].Text += strings.Repeat("x", 4000)
	}
	delta := client.PendingDelta(trajectory, map[string]int64{}, 9000)
	if len(delta.Events) != 1 || delta.Events[0].Seq != 1 {
		t.Fatalf("capped delta has %d events", len(delta.Events))
	}
	single := client.PendingDelta(trajectory, map[string]int64{}, 10)
	if len(single.Events) != 1 {
		t.Fatalf("an oversized first event must still be sent alone, got %d", len(single.Events))
	}
}

func TestPendingDeltaSendsAnOversizedEventWithoutContentAndMovesOn(t *testing.T) {
	trajectory := watchTrajectory()
	usage := &model.Usage{Input: 1200, Output: 300}
	for i := range trajectory.Events {
		if trajectory.Events[i].Seq == 2 {
			trajectory.Events[i].Text = strings.Repeat("x", 3<<20)
			trajectory.Events[i].Input = []byte(`"` + strings.Repeat("y", 1<<20) + `"`)
			trajectory.Events[i].Model = "claude-sonnet-5-5"
			trajectory.Events[i].Usage = usage
		}
	}
	delta := client.PendingDelta(trajectory, map[string]int64{}, 64<<10)
	if got := texts(delta.Events); got != "main 1,"+client.OmittedEventText+",main 3,sub 1,sub 2" {
		t.Fatalf("events = %s", got)
	}
	placeholder := delta.Events[1]
	if delta.Omitted != 1 || placeholder.Input != nil || placeholder.Usage != usage || placeholder.Model != "claude-sonnet-5-5" || placeholder.Seq != 2 {
		t.Fatalf("placeholder = %+v omitted=%d", placeholder, delta.Omitted)
	}
	if trajectory.Events[2].Text == client.OmittedEventText {
		t.Fatal("PendingDelta rewrote the caller's trajectory")
	}
}
