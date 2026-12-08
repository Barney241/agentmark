//go:build dev

package browser

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/pocketbase/dbx"

	"github.com/Barney241/agentmark/internal/web/devseed"
	"github.com/Barney241/agentmark/internal/websession"
)

type meSummary struct {
	ClockLabel string `json:"clockLabel"`
	ClockValue string `json:"clockValue"`
	Next       string `json:"next"`
}

const readMeSummary = `({
  clockLabel: document.querySelector("[data-me-clock-label]").textContent,
  clockValue: document.querySelector("[data-me-clock-value]").textContent,
  next: document.querySelector("[data-me-next]").textContent,
})`

func meSummaryIn(t *testing.T, ctx context.Context) meSummary {
	t.Helper()
	limited, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := chromedp.Do(limited, chromedp.Poll[chromedp.Void](`document.querySelector("[data-me-next]").textContent.length > 0`, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
		t.Fatalf("/me never said what to do next: %v", err)
	}
	got, err := chromedp.Run(ctx, chromedp.Evaluate[meSummary](readMeSummary))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestMePageCallsAFinishedRunFinished(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, viewport(1280, 900, false)); err != nil {
		t.Fatal(err)
	}
	signInAs(t, ctx, s, "Ada L.")
	got := meSummaryIn(t, ctx)
	if got.ClockLabel != "Finished" || got.ClockValue != "Done" {
		t.Errorf("a finished run's clock reads %q %q, want Finished Done", got.ClockLabel, got.ClockValue)
	}
	if strings.Contains(got.Next, "agentmark submit") {
		t.Errorf("a finished run is told to submit: %q", got.Next)
	}
}

func TestMePageStopsAskingForSubmitsOnceTheSessionCloses(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, viewport(1280, 900, false)); err != nil {
		t.Fatal(err)
	}
	signInAs(t, ctx, s, "Cara M.")
	if before := meSummaryIn(t, ctx); !strings.Contains(before.Next, "agentmark submit") {
		t.Fatalf("while the session is open /me says %q, want the submit hint", before.Next)
	}
	for _, status := range []string{"closed", "archived"} {
		t.Run(status, func(t *testing.T) {
			setWorkshopStatus(t, s, status)
			if err := open(ctx, s.server.URL, pageCase{path: "/me", ready: `.me-task`}); err != nil {
				t.Fatal(err)
			}
			got := meSummaryIn(t, ctx)
			if !strings.Contains(got.Next, "This session has closed") {
				t.Errorf("after the session is %s /me says %q", status, got.Next)
			}
			if strings.Contains(got.Next, "agentmark submit") {
				t.Errorf("after the session is %s /me still asks for a submit: %q", status, got.Next)
			}
		})
	}
}

func TestMePageDoesNotCallARunOutOfTimeSubmitted(t *testing.T) {
	s := startSite(t)
	cara := seededAttendee(t, s, "Cara M.")
	expire := func(t *testing.T, where string) {
		t.Helper()
		if _, err := s.app.DB().NewQuery("UPDATE assignment_tasks SET status = 'expired' WHERE run IN (SELECT id FROM runs WHERE participant = {:p})" + where).
			Bind(dbx.Params{"p": cara.participant}).Execute(); err != nil {
			t.Fatal(err)
		}
		if _, err := s.app.DB().NewQuery("UPDATE runs SET status = 'expired' WHERE participant = {:p}").Bind(dbx.Params{"p": cara.participant}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, viewport(1280, 900, false)); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		where string
		want  string
	}{
		{"one handed in", " AND position > 1", "You submitted 1 of"},
		{"none handed in", "", "Time ran out before any task was submitted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.app.DB().NewQuery("UPDATE assignment_tasks SET status = 'submitted' WHERE position = 1 AND run IN (SELECT id FROM runs WHERE participant = {:p})").
				Bind(dbx.Params{"p": cara.participant}).Execute(); err != nil {
				t.Fatal(err)
			}
			expire(t, tc.where)
			signInAs(t, ctx, s, "Cara M.")
			got := meSummaryIn(t, ctx)
			if !strings.Contains(got.Next, tc.want) || strings.Contains(got.Next, "Everything is submitted") {
				t.Errorf("/me says %q, want %q", got.Next, tc.want)
			}
			empty, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector(".me-empty")?.textContent || ""`))
			if err != nil {
				t.Fatal(err)
			}
			if empty != "No tasks left to work on." {
				t.Errorf("the empty active list reads %q", empty)
			}
		})
	}
}

func TestReopeningTheBriefShowsTheOrganizersChanges(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, viewport(1280, 900, false)); err != nil {
		t.Fatal(err)
	}
	signInAs(t, ctx, s, "Cara M.")
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		chromedp.Click(`.me-brief-toggle summary`),
		chromedp.WaitVisible(`.me-brief`),
	); err != nil {
		t.Fatalf("open the brief: %v", err)
	}
	const revised = "Revised brief: also cover the empty state."
	if _, err := s.app.DB().NewQuery("UPDATE tasks SET brief = {:brief}").Bind(dbx.Params{"brief": revised}).Execute(); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(limited,
		chromedp.Click(`.me-brief-toggle summary`),
		chromedp.Click(`.me-brief-toggle summary`),
		chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.querySelector(".me-brief")?.textContent === %q`, revised), chromedp.WithPollingTimeout(8*time.Second)),
	); err != nil {
		shown, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector(".me-brief")?.textContent || ""`))
		t.Fatalf("the reopened brief still reads %q: %v", shown, err)
	}
}

func TestPairingAndUpdateStatesAreAccessible(t *testing.T) {
	s := startSite(t)
	t.Run("join page pair status", func(t *testing.T) {
		ctx := newBrowser(t)
		typeJoinNameIn(t, ctx, s, "Dan P.")
		checkAxeHere(t, ctx, "/join waiting for the terminal")
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`(() => {
  const status = document.querySelector("[data-pair-status]");
  status.hidden = false;
  status.textContent = "You’re in, Dan P. Opening your session…";
  status.classList.add("pair-done");
})()`)); err != nil {
			t.Fatal(err)
		}
		checkAxeHere(t, ctx, "/join signed in")
	})
	t.Run("me page update flag", func(t *testing.T) {
		cara := seededAttendee(t, s, "Cara M.")
		if _, err := s.app.DB().NewQuery("UPDATE assignment_tasks SET interrupt_at = {:at} WHERE run IN (SELECT id FROM runs WHERE participant = {:p})").
			Bind(dbx.Params{"at": time.Now().UTC().Format("2006-01-02 15:04:05.000Z"), "p": cara.participant}).Execute(); err != nil {
			t.Fatal(err)
		}
		ctx := newBrowser(t)
		signInAs(t, ctx, s, "Cara M.")
		limited, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := chromedp.Do(limited, chromedp.WaitVisible(`.me-flag`)); err != nil {
			t.Fatalf("no update flag on Cara's tasks: %v", err)
		}
		checkAxeHere(t, ctx, "/me with an update flag")
	})
}

func checkAxeHere(t *testing.T, ctx context.Context, what string) {
	t.Helper()
	for _, dark := range []bool{false, true} {
		if err := chromedp.Do(ctx, viewport(1280, 900, dark), settle()); err != nil {
			t.Fatal(err)
		}
		violations, err := runAxe(ctx)
		if err != nil {
			t.Fatalf("axe: %v", err)
		}
		if len(violations) > 0 {
			t.Errorf("%s (dark=%t) has %d axe violations:%s", what, dark, len(violations), describe(violations))
		}
	}
}

func TestPairingFocusesTheMePage(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	pair := pairCodeIn(t, typeJoinNameIn(t, ctx, s, "Dan P.").Install)
	dan := seededAttendee(t, s, "Dan P.")
	if browser, err := websession.Bind(s.app, pair, dan.participant, dan.device); err != nil || browser == nil {
		t.Fatalf("bind the pairing: %v %v", browser, err)
	}
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		chromedp.WaitVisible(`.me-task`),
		chromedp.Poll[chromedp.Void](`document.activeElement === document.querySelector("main")`, chromedp.WithPollingTimeout(5*time.Second)),
	); err != nil {
		focused, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`location.pathname + " " + document.activeElement.tagName`))
		t.Fatalf("after pairing focus is on %s, want main on /me: %v", focused, err)
	}
	if err := open(ctx, s.server.URL, pageCase{path: "/me", ready: `.me-task`}); err != nil {
		t.Fatal(err)
	}
	if focused, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.activeElement.tagName`)); err != nil || focused == "MAIN" {
		t.Errorf("a plain visit to /me moves focus to %s (%v), want it left alone", focused, err)
	}
}

func TestReloadAfterTheTerminalJoinsSignsIn(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	pair := pairCodeIn(t, typeJoinNameIn(t, ctx, s, "Dan P.").Install)
	if err := chromedp.Do(ctx, chromedp.Navigate("about:blank")); err != nil {
		t.Fatal(err)
	}
	dan := seededAttendee(t, s, "Dan P.")
	if browser, err := websession.Bind(s.app, pair, dan.participant, dan.device); err != nil || browser == nil {
		t.Fatalf("bind the pairing: %v %v", browser, err)
	}
	limited, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		chromedp.Navigate(s.server.URL+"/join/"+devseed.WorkshopCode),
		chromedp.WaitVisible(`.join-status-ok`),
		chromedp.SendKeys(`#join-name`, "Dan P."),
		chromedp.WaitVisible(`.me-task`),
	); err != nil {
		text, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`location.href + " :: " + document.body.innerText.slice(0, 300)`))
		t.Fatalf("reloading the join page after the terminal joined did not sign in: %v (%s)", err, text)
	}
}
