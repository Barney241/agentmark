//go:build dev

package browser

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/Barney241/agentmark/internal/web/devseed"
)

const (
	readmeShotsEnv  = "AGENTMARK_README_SHOTS"
	readmeHost      = "agentmark.example.com"
	readmeShotWidth = 1280
	openFirstTask   = `document.querySelector(".tcard details").open = true; scrollTo(0, document.querySelector(".tcard").getBoundingClientRect().top + scrollY - 80)`
)

type readmeShot struct {
	page   pageCase
	height int64
	themes []string
}

func readmeShots() []readmeShot {
	both := []string{"light", "dark"}
	report := "/r/" + devseed.AdaReportSlug
	board := "/s/" + devseed.WorkshopCode
	return []readmeShot{
		{page: pageCase{name: "report", path: report, ready: `.tcard`}, height: 930, themes: both},
		{page: pageCase{name: "report-task", path: report, ready: `.tcard`, then: openFirstTask}, height: 800, themes: both},
		{page: pageCase{name: "leaderboard", path: board, ready: `.board-row`, then: expandFirstBoardRow}, height: 960, themes: both},
		{page: pageCase{name: "projector", path: board + "/projector", ready: `.proj-row`}, height: 900, themes: []string{"dark"}},
	}
}

func TestReadmeScreenshots(t *testing.T) {
	dir := os.Getenv(readmeShotsEnv)
	if dir == "" {
		t.Skipf("set %s to a directory to capture the README screenshots", readmeShotsEnv)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	base := "http://" + readmeHost
	s := startSiteAs(t, base)
	ctx := newBrowser(t,
		chromedp.Flag("host-resolver-rules", "MAP "+readmeHost+" "+s.server.Listener.Addr().String()),
		chromedp.Flag("disable-features", "HttpsUpgrades,HttpsFirstBalancedModeAutoEnable,Translate"),
	)
	for _, shot := range readmeShots() {
		for _, theme := range shot.themes {
			name := shot.page.name + "-" + theme + ".webp"
			if err := captureReadmeShot(ctx, base, shot, theme == "dark", filepath.Join(dir, name)); err != nil {
				t.Fatalf("capture %s: %v", name, err)
			}
		}
	}
}

func captureReadmeShot(ctx context.Context, base string, shot readmeShot, dark bool, path string) error {
	sharp := emulation.SetDeviceMetricsOverrideParams{Width: readmeShotWidth, Height: shot.height, DeviceScaleFactor: 2}
	if err := chromedp.Do(ctx, viewport(readmeShotWidth, shot.height, dark), chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, emulation.SetDeviceMetricsOverride, sharp)
		return err
	})); err != nil {
		return err
	}
	if err := open(ctx, base, shot.page); err != nil {
		return err
	}
	if err := chromedp.Do(ctx, chromedp.Sleep(500*time.Millisecond)); err != nil {
		return err
	}
	quality := int64(88)
	image, err := chromedp.Run(ctx, chromedp.Action[[]byte](func(ctx context.Context, target *chromedp.Target) ([]byte, error) {
		res, err := cdp.Call(ctx, target, page.CaptureScreenshot, page.CaptureScreenshotParams{
			Format:  page.CaptureScreenshotFormatWebp,
			Quality: &quality,
		})
		if err != nil {
			return nil, err
		}
		return res.Data, nil
	}))
	if err != nil {
		return err
	}
	return os.WriteFile(path, image, 0o644)
}
