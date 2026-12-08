package score_test

import (
	"net/http"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/score"
	"github.com/Barney241/agentmark/internal/store"
)

func (p *pipeline) passRetention() {
	p.t.Helper()
	p.session.Set("status", "closed")
	p.session.Set("closes_at", time.Now().UTC().AddDate(0, 0, -31))
	if err := p.app.Save(p.session); err != nil {
		p.t.Fatal(err)
	}
	if err := score.Purge(p.app, time.Now().UTC()); err != nil {
		p.t.Fatal(err)
	}
}

func TestFrozenScoresFollowLaterOverridesAndDismissals(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()
	flag := apptest.Save(t, p.app, "flags", map[string]any{"assignment_task": ada.Id, "kind": string(model.FlagTamper), "status": string(model.FlagConfirmed)})
	if _, err := score.ScoreAssignment(p.app, ada.Id); err != nil {
		t.Fatal(err)
	}
	frozen := p.result(ada)
	if !slices.Contains(frozen.Badges, score.BadgeTestTamper) {
		t.Fatalf("confirmed tamper badge missing: %v", frozen.Badges)
	}
	p.passRetention()

	rec := p.app.Do(http.MethodPost, "/api/am/admin/flags/"+flag.Id+"/dismiss", `{"reason":"replace directive was harmless"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", rec.Code, rec.Body.String())
	}
	p.drain()
	dismissed := p.result(ada)
	if slices.Contains(dismissed.Badges, score.BadgeTestTamper) {
		t.Fatalf("dismissed tamper still badged after retention: %v", dismissed.Badges)
	}
	if !reflect.DeepEqual(*dismissed.Scores, *frozen.Scores) {
		t.Fatalf("components must stay frozen: before %+v after %+v", frozen.Scores, dismissed.Scores)
	}

	rec = p.app.Do(http.MethodPut, "/api/am/admin/results/"+ada.Id+"/override", `{"total":70,"reason":"late appeal after review"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("override: %d %s", rec.Code, rec.Body.String())
	}
	if badges := p.result(ada).Badges; !slices.Contains(badges, score.BadgeAdjusted) {
		t.Fatalf("override after retention not badged: %v", badges)
	}
	if row := p.boardRow(ada); row.GetFloat("total") != 70 {
		t.Fatalf("board total = %v, want the override", row.GetFloat("total"))
	}

	rec = p.app.Do(http.MethodDelete, "/api/am/admin/results/"+ada.Id+"/override", `{"reason":"appeal withdrawn by the participant"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear override: %d %s", rec.Code, rec.Body.String())
	}
	if badges := p.result(ada).Badges; slices.Contains(badges, score.BadgeAdjusted) {
		t.Fatalf("cleared override still badged: %v", badges)
	}
}

func TestClosingASessionFreezesScoresWhenSomeoneNeverSubmitted(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	p.participant("Bob")
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()
	if err := score.FreezeSession(p.app, p.session.Id); err != nil {
		t.Fatalf("freeze with a run that has no submissions: %v", err)
	}
	if p.result(ada).Provisional {
		t.Fatal("Ada's score is still provisional after the session closed")
	}
}

func TestConcurrentFirstScoresEmitOneFeedEvent(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()
	for attempt := range 20 {
		if err := store.UpdateResult(p.app, ada.Id, map[string]any{"scores": nil}); err != nil {
			t.Fatal(err)
		}
		if _, err := p.app.DB().NewQuery("DELETE FROM feed_events").Execute(); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if _, err := score.ScoreAssignment(p.app, ada.Id); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if count := gradedEvents(t, p.app); count != 1 {
			t.Fatalf("attempt %d: %d graded feed events, want 1", attempt, count)
		}
	}
}

func gradedEvents(t *testing.T, app pbcore.App) int64 {
	t.Helper()
	count, err := app.CountRecords("feed_events", dbx.HashExp{"kind": string(model.FeedGraded)})
	if err != nil {
		t.Fatal(err)
	}
	return count
}
