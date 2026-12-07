//go:build dev

package devseed_test

import (
	"testing"
	"time"

	"github.com/pocketbase/dbx"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/web/devseed"
)

func TestSeedIsRepeatableAndCoversTheDemoCases(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	first, err := devseed.Seed(app, now)
	if err != nil {
		t.Fatal(err)
	}
	counts := func() map[string]int {
		out := map[string]int{}
		for _, collection := range []string{"sessions", "participants", "board_rows", "feed_events", "reports", "flags"} {
			total, err := app.CountRecords(collection)
			if err != nil {
				t.Fatal(err)
			}
			out[collection] = int(total)
		}
		return out
	}
	before := counts()
	if _, err := devseed.Seed(app, now); err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if after := counts(); len(after) != len(before) || after["board_rows"] != before["board_rows"] || after["participants"] != before["participants"] || after["reports"] != before["reports"] {
		t.Fatalf("seed is not repeatable: %v then %v", before, after)
	}

	workshop, err := app.FindRecordById("sessions", first.WorkshopID)
	if err != nil {
		t.Fatal(err)
	}
	if workshop.GetString("code") != devseed.WorkshopCode || !workshop.GetBool("public_board") {
		t.Fatalf("workshop session = %s public=%v", workshop.GetString("code"), workshop.GetBool("public_board"))
	}
	rows, err := app.CountRecords("board_rows", dbx.HashExp{"session": first.WorkshopID})
	if err != nil {
		t.Fatal(err)
	}
	if rows != 12 {
		t.Fatalf("workshop board has %d rows, want 12", rows)
	}
	canaryFlags, err := app.CountRecords("flags", dbx.NewExp("kind LIKE 'canary%'"))
	if err != nil {
		t.Fatal(err)
	}
	if canaryFlags == 0 {
		t.Fatal("no canary flags seeded")
	}
	private, err := app.FindRecordById("sessions", first.PrivateID)
	if err != nil {
		t.Fatal(err)
	}
	if private.GetBool("public_board") {
		t.Fatal("private session has a public board")
	}
	deleted, err := app.FindRecordById("reports", devseed.DeletedSlug)
	if err != nil || !deleted.GetBool("deleted") {
		t.Fatalf("deleted report missing: %v", err)
	}
}
