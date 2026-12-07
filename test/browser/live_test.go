//go:build dev

package browser

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/Barney241/agentmark/internal/live"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/web/devseed"
)

const (
	liveCost       = 7.25
	liveCostText   = "$7.25"
	liveAgents     = 4
	liveShotsEnv   = "AGENTMARK_LIVE_SHOTS"
	rowTextTimeout = 10 * time.Second
)

func (s *site) streamLiveSpend(t *testing.T, liveRunner string, costUSD float64, agents int) {
	t.Helper()
	streamed := false
	for _, assignmentID := range s.seed.Assignment[liveRunner] {
		metrics, err := s.app.FindFirstRecordByData("live_metrics", "assignment_task", assignmentID)
		if err != nil {
			continue
		}
		metrics.Set("cost_usd", 0)
		metrics.Set("active_agents", 0)
		if !streamed {
			metrics.Set("cost_usd", costUSD)
			metrics.Set("active_agents", agents)
			streamed = true
		}
		if err := s.app.Save(metrics); err != nil {
			t.Fatal(err)
		}
	}
	if !streamed {
		t.Fatalf("%s has no task streaming live metrics", liveRunner)
	}
	if err := live.RefreshBoard(s.app, s.seed.Runs[liveRunner]); err != nil {
		t.Fatal(err)
	}
}

func (s *site) finishRun(t *testing.T, liveRunner string) {
	t.Helper()
	run, err := s.app.FindRecordById("runs", s.seed.Runs[liveRunner])
	if err != nil {
		t.Fatal(err)
	}
	run.Set("status", string(model.RunFinished))
	if err := s.app.Save(run); err != nil {
		t.Fatal(err)
	}
	row, err := s.app.FindRecordById("board_rows", s.seed.BoardRows[liveRunner])
	if err != nil {
		t.Fatal(err)
	}
	row.Set(live.FieldLiveCost, 0)
	row.Set(live.FieldActiveAgents, 0)
	row.Set("cost_usd", 3.5)
	if err := s.app.Save(row); err != nil {
		t.Fatal(err)
	}
}

func rowText(ctx context.Context, rowSelector, liveRunner string) (string, error) {
	script := fmt.Sprintf(`(Array.from(document.querySelectorAll(%q)).find((row) => row.textContent.includes(%q)) || {}).textContent || ""`, rowSelector, liveRunner)
	return chromedp.Run(ctx, chromedp.Evaluate[string](script))
}

func agentsCell(ctx context.Context, liveRunner string) (string, error) {
	script := fmt.Sprintf(`((Array.from(document.querySelectorAll(".board-row")).find((row) => row.textContent.includes(%q)) || document).querySelector(".agents") || {}).textContent || ""`, liveRunner)
	return chromedp.Run(ctx, chromedp.Evaluate[string](script))
}

func waitForRow(ctx context.Context, rowSelector, liveRunner string, want, absent []string) (string, error) {
	deadline := time.Now().Add(rowTextTimeout)
	for {
		text, err := rowText(ctx, rowSelector, liveRunner)
		if err != nil {
			return "", err
		}
		if containsAll(text, want) && containsNone(text, absent) {
			return text, nil
		}
		if time.Now().After(deadline) {
			return text, fmt.Errorf("row %q never showed %q without %q", text, want, absent)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func containsAll(text string, parts []string) bool {
	for _, part := range parts {
		if !strings.Contains(text, part) {
			return false
		}
	}
	return true
}

func containsNone(text string, parts []string) bool {
	for _, part := range parts {
		if strings.Contains(text, part) {
			return false
		}
	}
	return true
}

func TestBoardAndProjectorShowLiveSpend(t *testing.T) {
	s := startSite(t)
	liveRunner := s.topRunningName(t)
	ctx := newBrowser(t)
	board := pageCase{name: "board", path: "/s/" + devseed.WorkshopCode, ready: `.board-row`}
	projector := pageCase{name: "projector", path: "/s/" + devseed.WorkshopCode + "/projector", ready: `.proj-row`}
	if err := chromedp.Do(ctx, viewport(1280, 900, false)); err != nil {
		t.Fatal(err)
	}
	if err := open(ctx, s.server.URL, board); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`window.__sameDocument = true`)); err != nil {
		t.Fatal(err)
	}
	s.streamLiveSpend(t, liveRunner, liveCost, liveAgents)
	if _, err := waitForRow(ctx, ".board-row", liveRunner, []string{liveCostText, "live", fmt.Sprintf("● %d", liveAgents)}, nil); err != nil {
		t.Fatalf("board: %v", err)
	}
	label, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(`Array.from(document.querySelectorAll(".board-row")).find((row) => row.textContent.includes(%q)).getAttribute("aria-label")`, liveRunner)))
	if err != nil || !strings.Contains(label, "cost "+liveCostText+" live, 4 active agents") {
		t.Fatalf("board row aria-label %q (%v)", label, err)
	}
	same, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`window.__sameDocument === true`))
	if err != nil || !same {
		t.Fatalf("the board reloaded instead of updating in place (%v)", err)
	}
	s.streamLiveSpend(t, liveRunner, liveCost, 0)
	if _, err := waitForRow(ctx, ".board-row", liveRunner, []string{liveCostText}, []string{"live", "●"}); err != nil {
		t.Fatalf("board after watch stopped: %v", err)
	}
	s.finishRun(t, liveRunner)
	if _, err := waitForRow(ctx, ".board-row", liveRunner, []string{"$3.50"}, []string{"live", "●"}); err != nil {
		t.Fatalf("board after the run finished: %v", err)
	}
	if cell, err := agentsCell(ctx, liveRunner); err != nil || cell != "—" {
		t.Fatalf("agents cell of a finished run = %q (%v), want a dash", cell, err)
	}

	s.streamLiveSpendAfterReset(t, liveRunner)
	if err := open(ctx, s.server.URL, projector); err != nil {
		t.Fatal(err)
	}
	if _, err := waitForRow(ctx, ".proj-row", liveRunner, []string{liveCostText, "live", fmt.Sprintf("● %d agents", liveAgents)}, nil); err != nil {
		t.Fatalf("projector: %v", err)
	}
	s.streamLiveSpend(t, liveRunner, liveCost+1, 1)
	if _, err := waitForRow(ctx, ".proj-row", liveRunner, []string{"$8.25", "● 1 agent"}, []string{"● 1 agents"}); err != nil {
		t.Fatalf("projector update: %v", err)
	}
	for _, dark := range []bool{false, true} {
		if err := chromedp.Do(ctx, viewport(1280, 900, dark)); err != nil {
			t.Fatal(err)
		}
		for _, p := range []pageCase{board, projector} {
			if err := open(ctx, s.server.URL, p); err != nil {
				t.Fatal(err)
			}
			violations, err := runAxe(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(violations) > 0 {
				t.Errorf("%s (dark %v) has %d axe violations:%s", p.path, dark, len(violations), describe(violations))
			}
		}
	}
	captureLiveShots(t, ctx, s.server.URL, board, projector)
}

func (s *site) streamLiveSpendAfterReset(t *testing.T, liveRunner string) {
	t.Helper()
	run, err := s.app.FindRecordById("runs", s.seed.Runs[liveRunner])
	if err != nil {
		t.Fatal(err)
	}
	run.Set("status", string(model.RunRunning))
	if err := s.app.Save(run); err != nil {
		t.Fatal(err)
	}
	s.streamLiveSpend(t, liveRunner, liveCost, liveAgents)
}

func captureLiveShots(t *testing.T, ctx context.Context, base string, pages ...pageCase) {
	dir := os.Getenv(liveShotsEnv)
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		for _, width := range []int64{1280, phoneWidth} {
			for _, dark := range []bool{false, true} {
				theme := map[bool]string{false: "light", true: "dark"}[dark]
				if err := chromedp.Do(ctx, viewport(width, 900, dark)); err != nil {
					t.Fatal(err)
				}
				if err := openDespiteNetworkChange(ctx, base, p); err != nil {
					t.Fatal(err)
				}
				if err := capture(ctx, filepath.Join(dir, fmt.Sprintf("%s-live-%d-%s.jpg", p.name, width, theme)), width); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func openDespiteNetworkChange(ctx context.Context, base string, p pageCase) error {
	var err error
	for range 3 {
		if err = open(ctx, base, p); err == nil || !strings.Contains(err.Error(), "ERR_NETWORK_CHANGED") {
			return err
		}
	}
	return err
}

func (s *site) streamsLive(name string) bool {
	for _, assignmentID := range s.seed.Assignment[name] {
		if _, err := s.app.FindFirstRecordByData("live_metrics", "assignment_task", assignmentID); err == nil {
			return true
		}
	}
	return false
}

func (s *site) topRunningName(t *testing.T) string {
	t.Helper()
	best, bestRank := "", 0
	for name, runID := range s.seed.Runs {
		run, err := s.app.FindRecordById("runs", runID)
		if err != nil || run.GetString("status") != string(model.RunRunning) {
			continue
		}
		row, err := s.app.FindRecordById("board_rows", s.seed.BoardRows[name])
		if err != nil || row.GetString("session") != s.seed.WorkshopID || !s.streamsLive(name) {
			continue
		}
		if rank := row.GetInt("rank"); rank > 0 && (bestRank == 0 || rank < bestRank) {
			best, bestRank = name, rank
		}
	}
	if best == "" || bestRank > 10 {
		t.Fatalf("no running participant in the projector's top 10 (best %q rank %d)", best, bestRank)
	}
	return best
}
