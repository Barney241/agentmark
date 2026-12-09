//go:build dev

package browser

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/Barney241/agentmark/internal/web/devseed"
)

type setupSection struct {
	Summary         string `json:"summary"`
	Recommendations int    `json:"recommendations"`
	NotesPresent    bool   `json:"notesPresent"`
	NotesOpen       bool   `json:"notesOpen"`
}

const readSetupSection = `({
  summary: document.querySelector("[data-setup-summary]").textContent,
  recommendations: document.querySelectorAll("[data-setup-recommendations] li").length,
  notesPresent: !!document.querySelector(".setup-notes"),
  notesOpen: document.querySelector(".setup-notes")?.open === true,
})`

func TestReportLeadsTheSetupFeedbackWithASummary(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		viewport(1280, 900, false),
		chromedp.Navigate(s.server.URL+"/r/"+devseed.AdaReportSlug),
		chromedp.WaitVisible(`[data-setup-summary]`),
	); err != nil {
		t.Fatal(err)
	}
	section, err := chromedp.Run(ctx, chromedp.Evaluate[setupSection](readSetupSection))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(section.Summary, "Tests ran before every hand-in") || section.Recommendations != 2 {
		t.Fatalf("setup section %+v", section)
	}
	if !section.NotesPresent || section.NotesOpen {
		t.Fatalf("per-task notes must sit in a closed disclosure: %+v", section)
	}
}

type testChangeNote struct {
	Verdict string `json:"verdict"`
	Label   string `json:"label"`
	Reason  string `json:"reason"`
}

const readTestChangeNote = `(() => {
  const note = document.querySelector("[data-test-changes]");
  return note ? { verdict: note.dataset.testChanges, label: note.querySelector(".badge").textContent, reason: note.querySelector(".change-reason").textContent } : { verdict: "", label: "", reason: "" };
})()`

func TestReportShowsTheJudgesReadOfChangedExistingTests(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		viewport(1280, 900, false),
		chromedp.Navigate(s.server.URL+"/r/"+devseed.AdaReportSlug),
		chromedp.WaitReady(`[data-test-changes]`),
	); err != nil {
		t.Fatal(err)
	}
	note, err := chromedp.Run(ctx, chromedp.Evaluate[testChangeNote](readTestChangeNote))
	if err != nil {
		t.Fatal(err)
	}
	if note.Verdict != "improved" || note.Label != "Improved" || !strings.Contains(note.Reason, "fake clock") {
		t.Fatalf("test change note %+v", note)
	}
}
