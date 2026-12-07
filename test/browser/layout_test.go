//go:build dev

package browser

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/Barney241/agentmark/internal/web/devseed"
)

const phoneWidth = 375

func TestPagesFitAPhoneWithoutSideScroll(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := signInWithin(ctx, s.server.URL, 20*time.Second); err != nil {
		t.Fatalf("admin sign-in: %v", err)
	}
	for _, p := range append(publicPages(), adminPages(s)...) {
		t.Run(p.name, func(t *testing.T) {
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
		})
	}
}

func TestThemeToggleSwitchesAndSurvivesReload(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	board := s.server.URL + "/s/" + devseed.WorkshopCode
	if err := chromedp.Do(ctx, viewport(1280, 900, true), chromedp.Navigate(board), chromedp.WaitVisible(`.board-row`)); err != nil {
		t.Fatal(err)
	}
	background, err := chromedp.Run(ctx, chromedp.Evaluate[string](`getComputedStyle(document.body).backgroundColor`))
	if err != nil {
		t.Fatal(err)
	}
	if !isDark(background) {
		t.Fatalf("with the OS in dark mode the page background is %s", background)
	}
	if err := chromedp.Do(ctx, chromedp.Click(`[data-theme-toggle]`)); err != nil {
		t.Fatal(err)
	}
	if theme := currentTheme(t, ctx); theme != "light" {
		t.Fatalf("after toggling from dark the page theme is %q, want light", theme)
	}
	stored, err := chromedp.Run(ctx, chromedp.Evaluate[string](`localStorage.getItem("am-theme") || ""`))
	if err != nil {
		t.Fatal(err)
	}
	if stored != "light" {
		t.Fatalf("stored theme %q, want light", stored)
	}
	if err := chromedp.Do(ctx, chromedp.Navigate(board), chromedp.WaitVisible(`.board-row`)); err != nil {
		t.Fatal(err)
	}
	if theme := currentTheme(t, ctx); theme != "light" {
		t.Fatalf("after reload the page theme is %q, want light", theme)
	}
}

func isDark(cssColor string) bool {
	var r, g, b int
	if _, err := fmt.Sscanf(cssColor, "rgb(%d, %d, %d)", &r, &g, &b); err != nil {
		return false
	}
	return r+g+b < 3*80
}

func TestPrivateBoardSaysSo(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, viewport(1280, 900, false), chromedp.Navigate(s.server.URL+"/s/"+devseed.PrivateCode), chromedp.WaitVisible(`.state`)); err != nil {
		t.Fatal(err)
	}
	text, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector("main").textContent`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "This leaderboard is private") {
		t.Fatalf("private board shows %q", truncate(text, 300))
	}
	rows, err := chromedp.Run(ctx, chromedp.Evaluate[int](`document.querySelectorAll(".board-row, .feed-list li").length`))
	if err != nil {
		t.Fatal(err)
	}
	if rows > 0 {
		t.Fatalf("private board renders %d rows or feed items", rows)
	}
}

func currentTheme(t *testing.T, ctx context.Context) string {
	t.Helper()
	theme, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.documentElement.getAttribute("data-theme") || ""`))
	if err != nil {
		t.Fatal(err)
	}
	return theme
}

const widestElements = `[...document.querySelectorAll("body *")]
  .filter((el) => el.getBoundingClientRect().right > document.documentElement.clientWidth + 1)
  .filter((el) => !el.parentElement || el.parentElement.getBoundingClientRect().right <= document.documentElement.clientWidth + 1)
  .slice(0, 6)
  .map((el) => el.tagName.toLowerCase() + (el.className && typeof el.className === "string" ? "." + el.className.trim().split(/\s+/).join(".") : "") + " " + Math.round(el.getBoundingClientRect().right))`
