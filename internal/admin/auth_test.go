package admin

import (
	"strings"
	"testing"
	"time"
)

func TestFailureDelayGrowsAfterFreeFailuresAndCaps(t *testing.T) {
	cases := map[int]time.Duration{0: 0, 4: 0, 5: 2 * time.Second, 6: 4 * time.Second, 9: 32 * time.Second, 10: MaxDelay, 500: MaxDelay}
	for previous, want := range cases {
		if got := FailureDelay(previous); got != want {
			t.Errorf("FailureDelay(%d) = %s, want %s", previous, got, want)
		}
	}
}

func TestParseRosterKeepsValidRowsAndExplainsRejects(t *testing.T) {
	text := strings.Join([]string{
		"email,display_name,track",
		" Ada@Example.com , Ada L., backend",
		"bob@example.com",
		"",
		"not-an-email,Nobody",
		"ADA@example.com,Ada again",
		`"carol@example.com,Carol`,
		"dan@example.com," + strings.Repeat("d", 200),
	}, "\r\n")
	entries, result := ParseRoster(text)
	want := []rosterEntry{
		{line: 2, email: "ada@example.com", displayName: "Ada L.", track: "backend"},
		{line: 3, email: "bob@example.com"},
		{line: 8, email: "dan@example.com", displayName: strings.Repeat("d", maxActorNameLength)},
	}
	if len(entries) != len(want) {
		t.Fatalf("entries %+v", entries)
	}
	for i := range want {
		if entries[i] != want[i] {
			t.Errorf("entry %d = %+v, want %+v", i, entries[i], want[i])
		}
	}
	rejected := []Rejected{{Line: 5, Reason: ReasonMissingEmail}, {Line: 6, Reason: ReasonDuplicateEmail}, {Line: 7, Reason: ReasonBadCSV}}
	if len(result.Rejected) != len(rejected) {
		t.Fatalf("rejected %+v", result.Rejected)
	}
	for i := range rejected {
		if result.Rejected[i] != rejected[i] {
			t.Errorf("rejected %d = %+v, want %+v", i, result.Rejected[i], rejected[i])
		}
	}
}

func TestParseRosterReadsNameOnlyRows(t *testing.T) {
	entries, result := ParseRoster(",  Grace   Hopper ,fe\nalan@example.com,Alan\n,grace hopper\n,\n," + strings.Repeat("g", 41) + "\n")
	want := []rosterEntry{
		{line: 1, displayName: "Grace Hopper", track: "fe"},
		{line: 2, email: "alan@example.com", displayName: "Alan"},
	}
	if len(entries) != len(want) || entries[0] != want[0] || entries[1] != want[1] {
		t.Fatalf("entries %+v", entries)
	}
	if len(result.Rejected) != 3 || result.Rejected[0] != (Rejected{Line: 3, Reason: ReasonDuplicateName}) ||
		result.Rejected[1] != (Rejected{Line: 4, Reason: ReasonMissingEmail}) || !strings.HasPrefix(result.Rejected[2].Reason, ReasonInvalidName) {
		t.Fatalf("rejected %+v", result.Rejected)
	}
	names, _ := ParseRoster("display_name\nAda Lovelace\nBob,be\n")
	if len(names) != 2 || names[0] != (rosterEntry{line: 2, displayName: "Ada Lovelace"}) || names[1] != (rosterEntry{line: 3, displayName: "Bob", track: "be"}) {
		t.Fatalf("names-only roster %+v", names)
	}
}

func TestParseRosterWithoutHeaderKeepsFirstLine(t *testing.T) {
	entries, result := ParseRoster("ada@example.com,Ada\n")
	if len(entries) != 1 || len(result.Rejected) != 0 || entries[0].line != 1 {
		t.Fatalf("entries %+v rejected %+v", entries, result.Rejected)
	}
}
