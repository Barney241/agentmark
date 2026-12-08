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

type attendee struct {
	participant string
	device      string
}

func seededAttendee(t *testing.T, s *site, name string) attendee {
	t.Helper()
	participant, err := s.app.FindFirstRecordByFilter("participants", "session = {:s} && display_name = {:n}", dbx.Params{"s": s.seed.WorkshopID, "n": name})
	if err != nil {
		t.Fatalf("participant %s: %v", name, err)
	}
	device, err := s.app.FindFirstRecordByFilter("devices", "participant = {:p}", dbx.Params{"p": participant.Id})
	if err != nil {
		t.Fatalf("device of %s: %v", name, err)
	}
	return attendee{participant: participant.Id, device: device.Id}
}

func signInAs(t *testing.T, ctx context.Context, s *site, name string) {
	t.Helper()
	who := seededAttendee(t, s, name)
	code, _, err := websession.MintSignin(s.app, who.participant, who.device)
	if err != nil {
		t.Fatal(err)
	}
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		chromedp.Navigate(s.server.URL+"/signin/"+code),
		chromedp.WaitVisible(`.me-task`),
	); err != nil {
		text, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`location.href + " :: " + document.body.innerText.slice(0, 300)`))
		t.Fatalf("sign in as %s: %v (%s)", name, err, text)
	}
	where, err := chromedp.Run(ctx, chromedp.Evaluate[string](`location.pathname + location.search + location.hash`))
	if err != nil {
		t.Fatal(err)
	}
	if where != "/me" {
		t.Fatalf("after sign-in the address bar shows %s, want /me without the code", where)
	}
}

func signedInPages() []pageCase {
	return []pageCase{
		{name: "me", path: "/me", ready: `.me-task`, mobile: true},
		{name: "landing-signed-in", path: "/", ready: `.continue-card`, mobile: true},
		{name: "board-signed-in", path: "/s/" + devseed.WorkshopCode, ready: `.board-row.is-you`, mobile: true},
		{name: "report-signed-in", path: "/r/" + devseed.AdaReportSlug, ready: `.tcard`, mobile: true},
	}
}

func TestSignedOutMePagePointsToTheTerminal(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := open(ctx, s.server.URL, pageCase{path: "/me", ready: `.state`}); err != nil {
		t.Fatal(err)
	}
	text, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector("main").innerText`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Run agentmark open in your terminal to sign in here") {
		t.Errorf("signed-out /me says %q", text)
	}
	viewerBars, err := chromedp.Run(ctx, chromedp.Evaluate[int](`document.querySelectorAll("[data-viewer]").length`))
	if err != nil {
		t.Fatal(err)
	}
	if viewerBars != 0 {
		t.Errorf("a browser without a session shows %d viewer bars", viewerBars)
	}
}

func TestMePageShowsTheAttendeesActiveTasks(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, viewport(1280, 900, false)); err != nil {
		t.Fatal(err)
	}
	signInAs(t, ctx, s, "Cara M.")
	if err := chromedp.Do(ctx, chromedp.WaitVisible(`.me-live .agents-on`), settle()); err != nil {
		t.Fatal(err)
	}
	got, err := chromedp.Run(ctx, chromedp.Evaluate[map[string]string](`({
  clock: document.querySelector("[data-me-clock-value]").textContent,
  progress: document.querySelector("[data-me-progress]").textContent,
  active: document.querySelector("[data-me-active]").innerText,
  header: document.querySelector("header").innerText,
})`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got["header"], "Signed in as Cara M.") {
		t.Errorf("header reads %q", got["header"])
	}
	if !strings.Contains(got["progress"], "of 3") {
		t.Errorf("progress reads %q, want submitted X of 3", got["progress"])
	}
	if got["clock"] == "" || got["clock"] == "—" {
		t.Errorf("session clock is empty: %q", got["clock"])
	}
	for _, want := range []string{"Task ", "agentmark-" + devseed.WorkshopCode + "/", "In progress", "active agent"} {
		if !strings.Contains(got["active"], want) {
			t.Errorf("active tasks miss %q: %q", want, got["active"])
		}
	}
	for _, other := range []string{"Ada L.", "Dan P.", "Lena R."} {
		if strings.Contains(got["active"], other) {
			t.Errorf("/me shows another attendee, %s", other)
		}
	}
	if err := chromedp.Do(ctx,
		chromedp.Click(`.me-brief-toggle summary`),
		chromedp.WaitVisible(`.me-brief`),
	); err != nil {
		t.Fatalf("open the task brief: %v", err)
	}
}

func TestSignedInHeaderFollowsTheAttendee(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, viewport(1280, 900, false)); err != nil {
		t.Fatal(err)
	}
	signInAs(t, ctx, s, "Ada L.")
	for _, p := range signedInPages() {
		t.Run(p.name, func(t *testing.T) {
			if err := open(ctx, s.server.URL, p); err != nil {
				t.Fatal(err)
			}
			header, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector("[data-viewer]")?.innerText || ""`))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"Signed in as Ada L.", "My session", "Sign out"} {
				if !strings.Contains(header, want) {
					t.Errorf("%s header misses %q: %q", p.path, want, header)
				}
			}
		})
	}
	t.Run("board highlights the attendee", func(t *testing.T) {
		if err := open(ctx, s.server.URL, signedInPages()[2]); err != nil {
			t.Fatal(err)
		}
		mine, err := chromedp.Run(ctx, chromedp.Evaluate[string](`[...document.querySelectorAll(".board-row.is-you")].map((row) => row.innerText).join("|")`))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(mine, "Ada L.") || strings.Count(mine, "|") != 0 {
			t.Errorf("highlighted rows: %q, want only Ada's", mine)
		}
	})
	t.Run("report tells the owner it is theirs", func(t *testing.T) {
		if err := open(ctx, s.server.URL, signedInPages()[3]); err != nil {
			t.Fatal(err)
		}
		panels, err := chromedp.Run(ctx, chromedp.Evaluate[int](`document.querySelectorAll("[data-report-owner-panel]").length`))
		if err != nil {
			t.Fatal(err)
		}
		if panels != 1 {
			t.Errorf("owner sees %d owner panels on their report, want 1", panels)
		}
	})
	t.Run("someone else's report has no owner panel", func(t *testing.T) {
		if err := open(ctx, s.server.URL, pageCase{path: "/r/" + s.seed.Reports["Bob K."], ready: `.tcard`}); err != nil {
			t.Fatal(err)
		}
		panels, err := chromedp.Run(ctx, chromedp.Evaluate[int](`document.querySelectorAll("[data-report-owner-panel]").length`))
		if err != nil {
			t.Fatal(err)
		}
		if panels != 0 {
			t.Errorf("Ada sees an owner panel on Bob's report")
		}
	})
	t.Run("sign out", func(t *testing.T) {
		limited, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := chromedp.Do(limited,
			chromedp.Navigate(s.server.URL+"/me"),
			chromedp.WaitVisible(`[data-viewer] button[type=submit]`),
			chromedp.Click(`[data-viewer] button[type=submit]`),
			chromedp.WaitVisible(`.hero`),
			chromedp.Navigate(s.server.URL+"/me"),
			chromedp.WaitVisible(`.state`),
		); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSignedInPagesAreAccessibleAndFitAPhone(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, viewport(1280, 900, false)); err != nil {
		t.Fatal(err)
	}
	signInAs(t, ctx, s, "Cara M.")
	pages := append(signedInPages(), pageCase{name: "me-signed-out", path: "/me", ready: `.state`, mobile: true})
	for _, p := range pages[:len(pages)-1] {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/axe/dark=%t", p.name, dark), func(t *testing.T) {
				checkAxe(t, ctx, s, p, dark)
			})
		}
		t.Run(p.name+"/phone", func(t *testing.T) {
			checkPhoneFit(t, ctx, s, p)
		})
	}
	other := newBrowser(t)
	signedOut := pages[len(pages)-1]
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("%s/axe/dark=%t", signedOut.name, dark), func(t *testing.T) {
			checkAxe(t, other, s, signedOut, dark)
		})
	}
	t.Run(signedOut.name+"/phone", func(t *testing.T) {
		checkPhoneFit(t, other, s, signedOut)
	})
}

func checkAxe(t *testing.T, ctx context.Context, s *site, p pageCase, dark bool) {
	t.Helper()
	if err := chromedp.Do(ctx, viewport(1280, 900, dark)); err != nil {
		t.Fatal(err)
	}
	if err := open(ctx, s.server.URL, p); err != nil {
		t.Fatalf("open %s: %v", p.path, err)
	}
	violations, err := runAxe(ctx)
	if err != nil {
		t.Fatalf("axe: %v", err)
	}
	if len(violations) > 0 {
		t.Errorf("%s has %d axe violations:%s", p.path, len(violations), describe(violations))
	}
}

func checkPhoneFit(t *testing.T, ctx context.Context, s *site, p pageCase) {
	t.Helper()
	if err := chromedp.Do(ctx, viewport(phoneWidth, 800, false)); err != nil {
		t.Fatal(err)
	}
	if err := open(ctx, s.server.URL, p); err != nil {
		t.Fatalf("open %s: %v", p.path, err)
	}
	width, err := chromedp.Run(ctx, chromedp.Evaluate[int](`document.documentElement.scrollWidth`))
	if err != nil {
		t.Fatal(err)
	}
	if width > phoneWidth {
		wide, _ := chromedp.Run(ctx, chromedp.Evaluate[[]string](widestElements))
		t.Errorf("%s scrolls sideways at %d px: content is %d px wide; widest: %v", p.path, phoneWidth, width, wide)
	}
	cut, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](truncatedText))
	if err != nil {
		t.Fatal(err)
	}
	if len(cut) > 0 {
		t.Errorf("%s cuts text off at %d px: %v", p.path, phoneWidth, cut)
	}
}

func TestJoinPageSignsTheBrowserInWhenTheTerminalJoins(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	got := typeJoinNameIn(t, ctx, s, "Dan P.")
	pair := pairCodeIn(t, got.Install)
	waiting, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector("[data-pair-status]").textContent`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(waiting, "Waiting for your terminal") {
		t.Errorf("pair status reads %q before the terminal joins", waiting)
	}
	dan := seededAttendee(t, s, "Dan P.")
	browser, err := websession.Bind(s.app, pair, dan.participant, dan.device)
	if err != nil || browser == nil {
		t.Fatalf("bind the pairing: browser=%v err=%v", browser, err)
	}
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		chromedp.Poll[chromedp.Void](`document.querySelector("[data-pair-status]")?.textContent.includes("You’re in")`, chromedp.WithPollingTimeout(10*time.Second)),
		chromedp.WaitVisible(`.me-task`),
	); err != nil {
		text, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`location.href + " :: " + document.body.innerText.slice(0, 300)`))
		t.Fatalf("the join page did not switch to /me: %v (%s)", err, text)
	}
	where, err := chromedp.Run(ctx, chromedp.Evaluate[string](`location.pathname`))
	if err != nil {
		t.Fatal(err)
	}
	if where != "/me" {
		t.Errorf("after pairing the page is %s, want /me", where)
	}
	if _, err := s.app.FindFirstRecordByFilter("web_sessions", "participant = {:p}", dbx.Params{"p": dan.participant}); err != nil {
		t.Errorf("no web session for Dan after pairing: %v", err)
	}
}
