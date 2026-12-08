//go:build dev

package browser

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/Barney241/agentmark/internal/web/devseed"
)

const shotsEnv = "AGENTMARK_WEB_SHOTS"

type pageCase struct {
	name   string
	path   string
	ready  string
	admin  bool
	mobile bool
	then   string
}

const expandFirstBoardRow = `document.querySelector(".board-row .row-main").click()`

func publicPages() []pageCase {
	return []pageCase{
		{name: "landing", path: "/", ready: `.hero`, mobile: true},
		{name: "tasks", path: "/tasks", ready: `.task-card`},
		{name: "join", path: "/join", ready: `.join-form`, mobile: true},
		{name: "join-ready", path: "/join/" + devseed.WorkshopCode, ready: `.join-status-ok`, mobile: true, then: fillJoinName},
		{name: "join-unknown", path: "/join/NOPE-0000", ready: `.join-status-bad`, mobile: true},
		{name: "board", path: "/s/" + devseed.WorkshopCode, ready: `.board-row`, mobile: true},
		{name: "board-expanded", path: "/s/" + devseed.WorkshopCode, ready: `.board-row`, mobile: true, then: expandFirstBoardRow},
		{name: "board-closed", path: "/s/" + devseed.ClosedCode, ready: `.board-row`},
		{name: "board-private", path: "/s/" + devseed.PrivateCode, ready: `.state`},
		{name: "projector", path: "/s/" + devseed.WorkshopCode + "/projector", ready: `.proj-row`, mobile: true},
		{name: "report", path: "/r/" + devseed.AdaReportSlug, ready: `.tcard`, mobile: true},
		{name: "report-deleted", path: "/r/" + devseed.DeletedSlug, ready: `.state`},
		{name: "not-found", path: "/r/nothing-here-0", ready: `.state`},
	}
}

func adminPages(s *site) []pageCase {
	workshop := s.seed.WorkshopID
	greta := s.seed.Assignment["Greta H."][0]
	return []pageCase{
		{name: "admin-sessions", path: "/admin", ready: `.admin-main table`, admin: true},
		{name: "admin-session", path: "/admin/s/" + workshop, ready: `.admin-main form`, admin: true},
		{name: "admin-roster", path: "/admin/s/" + workshop + "/roster", ready: `.admin-main table`, admin: true},
		{name: "admin-monitor", path: "/admin/s/" + workshop + "/monitor", ready: `.mchip`, admin: true},
		{name: "admin-submissions", path: "/admin/s/" + workshop + "/submissions", ready: `.admin-main table`, admin: true},
		{name: "admin-submission", path: "/admin/sub/" + greta, ready: `.diff`, admin: true},
		{name: "admin-flags", path: "/admin/flags", ready: `.admin-main table`, admin: true},
		{name: "admin-tasks", path: "/admin/tasks", ready: `.admin-main table`, admin: true},
		{name: "admin-pricing", path: "/admin/pricing", ready: `.admin-main table`, admin: true},
		{name: "admin-data", path: "/admin/data", ready: `.danger-zone`, admin: true},
		{name: "admin-audit", path: "/admin/log", ready: `.admin-main table`, admin: true},
	}
}

func settle() chromedp.Action[chromedp.Void] {
	return chromedp.Sleep(700 * time.Millisecond)
}

func open(ctx context.Context, base string, p pageCase) error {
	limited, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	steps := []chromedp.Action[chromedp.Void]{chromedp.Navigate(base + p.path), chromedp.WaitVisible(p.ready), settle()}
	if p.then != "" {
		steps = append(steps, chromedp.Evaluate[chromedp.Void](p.then), settle())
	}
	if err := chromedp.Do(limited, steps...); err != nil {
		errs, _ := pageErrors(ctx)
		text, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.body.innerText.slice(0, 300)`))
		return fmt.Errorf("%w (page errors %v, text %q)", err, errs, text)
	}
	errs, err := pageErrors(ctx)
	if err != nil {
		return err
	}
	if len(errs) > 0 {
		return fmt.Errorf("page errors on %s: %v", p.path, errs)
	}
	return nil
}

func TestPagesAreAccessible(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := signInWithin(ctx, s.server.URL, 20*time.Second); err != nil {
		t.Fatalf("admin sign-in: %v", err)
	}
	for _, p := range append(publicPages(), adminPages(s)...) {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			t.Run(p.name+"/"+theme, func(t *testing.T) {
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
			})
		}
	}
}

const maxShotHeight = 5200

func TestScreenshots(t *testing.T) {
	dir := os.Getenv(shotsEnv)
	if dir == "" {
		t.Skipf("set %s to a directory to capture screenshots", shotsEnv)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := startSite(t)
	ctx := newBrowser(t)
	if err := signInWithin(ctx, s.server.URL, 20*time.Second); err != nil {
		t.Fatalf("admin sign-in: %v", err)
	}
	pages := append(publicPages(), adminPages(s)...)
	pages = append(pages, pageCase{name: "admin-login", path: "/admin/login", ready: `form[data-login]`})
	for _, p := range pages {
		widths := []int64{1280}
		if p.mobile {
			widths = append(widths, 375)
		}
		for _, width := range widths {
			for _, dark := range []bool{false, true} {
				theme := map[bool]string{false: "light", true: "dark"}[dark]
				name := fmt.Sprintf("%s-%d-%s.jpg", p.name, width, theme)
				if p.name == "admin-login" {
					if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`fetch("/api/am/admin/logout", {method: "POST"})`, chromedp.EvalAwaitPromise)); err != nil {
						t.Fatal(err)
					}
				}
				if err := chromedp.Do(ctx, viewport(width, 900, dark)); err != nil {
					t.Fatal(err)
				}
				if err := open(ctx, s.server.URL, p); err != nil {
					t.Fatalf("open %s: %v", p.path, err)
				}
				if err := capture(ctx, filepath.Join(dir, name), width); err != nil {
					t.Fatalf("capture %s: %v", name, err)
				}
			}
		}
	}
	t.Logf("screenshots in %s", dir)
}

func capture(ctx context.Context, path string, width int64) error {
	if err := chromedp.Do(ctx, fitViewportToContent(width), chromedp.Sleep(300*time.Millisecond)); err != nil {
		return err
	}
	shot, err := chromedp.Run(ctx, chromedp.Action[[]byte](func(ctx context.Context, target *chromedp.Target) ([]byte, error) {
		height, err := contentHeight(ctx, target)
		if err != nil {
			return nil, err
		}
		scale := math.Min(1, 1024/float64(width))
		quality := int64(82)
		res, err := cdp.Call(ctx, target, page.CaptureScreenshot, page.CaptureScreenshotParams{
			Format:  page.CaptureScreenshotFormatJpeg,
			Quality: &quality,
			Clip:    &page.Viewport{Width: float64(width), Height: height, Scale: scale},
		})
		if err != nil {
			return nil, err
		}
		return res.Data, nil
	}))
	if err != nil {
		return err
	}
	return os.WriteFile(path, shot, 0o644)
}

func fitViewportToContent(width int64) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		height, err := contentHeight(ctx, target)
		if err != nil {
			return err
		}
		metrics := emulation.SetDeviceMetricsOverrideParams{Width: width, Height: int64(height), DeviceScaleFactor: 1, Mobile: width < 600}
		_, err = cdp.Call(ctx, target, emulation.SetDeviceMetricsOverride, metrics)
		return err
	})
}

func contentHeight(ctx context.Context, target *chromedp.Target) (float64, error) {
	metrics, err := cdp.Call(ctx, target, page.GetLayoutMetrics, cdp.Empty{})
	if err != nil {
		return 0, err
	}
	return math.Min(math.Ceil(metrics.CSSContentSize.Height), maxShotHeight), nil
}

func TestBoardUpdatesInRealtime(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	board := s.server.URL + "/s/" + devseed.WorkshopCode
	if err := chromedp.Do(ctx, viewport(1280, 900, false), chromedp.Navigate(board), chromedp.WaitVisible(`.board-row`), settle(),
		chromedp.Evaluate[chromedp.Void](`window.__noReload = true`)); err != nil {
		t.Fatal(err)
	}
	row, err := s.app.FindRecordById("board_rows", s.seed.BoardRows["Lena R."])
	if err != nil {
		t.Fatal(err)
	}
	row.Set("total", 97.3)
	row.Set("rank", 1)
	row.Set("display_name", "Lena R. (live)")
	if err := s.app.Save(row); err != nil {
		t.Fatal(err)
	}
	var text string
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		text, err = chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector(".board-rows").textContent`))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, "Lena R. (live)") && strings.Contains(text, "97.3") {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if !strings.Contains(text, "Lena R. (live)") || !strings.Contains(text, "97.3") {
		t.Fatalf("board did not show the realtime update; rows text: %q", truncate(text, 400))
	}
	kept, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`window.__noReload === true`))
	if err != nil {
		t.Fatal(err)
	}
	if !kept {
		t.Fatal("page reloaded instead of updating in place")
	}
	first, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector(".board-row .who").textContent`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first, "Lena R. (live)") {
		t.Fatalf("updated row did not move to rank 1, first row is %q", first)
	}
}

func TestKeyboardReachesSkipLinkAndMain(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, viewport(1280, 900, false), chromedp.Navigate(s.server.URL+"/s/"+devseed.WorkshopCode), chromedp.WaitVisible(`.board-row`),
		chromedp.KeyEvent("\t")); err != nil {
		t.Fatal(err)
	}
	focused, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.activeElement.getAttribute("href") || document.activeElement.tagName`))
	if err != nil {
		t.Fatal(err)
	}
	if focused != "#main" {
		t.Fatalf("first Tab should focus the skip link, got %q", focused)
	}
	outline, err := chromedp.Run(ctx, chromedp.Evaluate[string](`getComputedStyle(document.activeElement).outlineStyle`))
	if err != nil {
		t.Fatal(err)
	}
	if outline == "none" {
		t.Fatalf("skip link has no visible focus outline")
	}
}

func TestBoardRowExpandsFromTheKeyboard(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, viewport(1280, 900, false), chromedp.Navigate(s.server.URL+"/s/"+devseed.WorkshopCode), chromedp.WaitVisible(`.board-row`),
		chromedp.Evaluate[chromedp.Void](`document.querySelector(".board-row .row-main").focus()`), chromedp.KeyEvent("\r"), settle()); err != nil {
		t.Fatal(err)
	}
	state := `(() => { const b = document.querySelector(".board-row .row-main"); const d = document.getElementById(b.getAttribute("aria-controls")); return b.getAttribute("aria-expanded") + " " + (d && !d.hidden && d.getBoundingClientRect().height > 0) + " " + (document.activeElement === b); })()`
	opened, err := chromedp.Run(ctx, chromedp.Evaluate[string](state))
	if err != nil {
		t.Fatal(err)
	}
	if opened != "true true true" {
		t.Fatalf("Enter on the first row should expand it and keep focus, got %q", opened)
	}
	if err := chromedp.Do(ctx, chromedp.KeyEvent("\r"), settle()); err != nil {
		t.Fatal(err)
	}
	closed, err := chromedp.Run(ctx, chromedp.Evaluate[string](state))
	if err != nil {
		t.Fatal(err)
	}
	if closed != "false false true" {
		t.Fatalf("second Enter should collapse the row, got %q", closed)
	}
}

const dashboardEnv = "AGENTMARK_PB_DASHBOARD_URL"

func TestPocketBaseDashboardRendersUnderTheSiteHeaders(t *testing.T) {
	url := os.Getenv(dashboardEnv)
	if url == "" {
		t.Skipf("set %s to a running agentmarkd's /_/ URL", dashboardEnv)
	}
	ctx := newBrowser(t)
	dashboard := pageCase{name: "pb-dashboard", path: "", ready: `input[type="password"]`}
	if err := chromedp.Do(ctx, viewport(1280, 800, false)); err != nil {
		t.Fatal(err)
	}
	if err := open(ctx, url, dashboard); err != nil {
		t.Fatalf("PocketBase dashboard: %v", err)
	}
	if dir := os.Getenv(shotsEnv); dir != "" {
		if err := capture(ctx, filepath.Join(dir, "pb-dashboard-1280-light.jpg"), 1280); err != nil {
			t.Fatal(err)
		}
	}
}
