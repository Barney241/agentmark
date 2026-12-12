//go:build dev

package browser

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/web/devfixtures"
	"github.com/Barney241/agentmark/internal/web/devseed"
)

//go:embed testdata/axe.min.js
var axeSource string

type site struct {
	app    *apptest.App
	server *httptest.Server
	seed   devseed.Result
}

func chromePath() string {
	for _, env := range []string{"AGENTMARK_CHROME", "PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH", "CHROME_PATH"} {
		if path := os.Getenv(env); path != "" {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path
			}
		}
	}
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "chrome"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

func startSite(t *testing.T) *site {
	t.Helper()
	return startSiteAs(t, "")
}

func startSiteAs(t *testing.T, publicURL string) *site {
	t.Helper()
	devfixtures.Enable()
	t.Cleanup(devfixtures.Disable)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if publicURL == "" {
		publicURL = "http://" + listener.Addr().String()
	}
	app := apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_PUBLIC_URL": publicURL}))
	result, err := devseed.Seed(app, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(app.Handler)
	server.Listener.Close()
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return &site{app: app, server: server, seed: result}
}

func newBrowser(t *testing.T, flags ...chromedp.ExecAllocatorOption) context.Context {
	t.Helper()
	path := chromePath()
	if path == "" {
		skipWithoutBrowser(t, "no Chrome or Chromium found; set AGENTMARK_CHROME to run browser tests")
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(path),
		chromedp.Flag("headless", true),
		chromedp.Flag("hide-scrollbars", true),
		chromedp.NoSandbox,
		chromedp.Flag("disable-breakpad", true),
		chromedp.Flag("disable-crash-reporter", true),
		chromedp.UserDataDir(t.TempDir()),
		chromedp.WindowSize(1280, 900),
	)
	opts = append(opts, flags...)
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, cancelCtx := chromedp.NewContext(allocCtx)
	ctx, cancelTimeout := context.WithTimeout(ctx, 4*time.Minute)
	t.Cleanup(func() {
		cancelTimeout()
		cancelCtx()
		cancelAlloc()
	})
	if err := chromedp.Do(ctx); err != nil {
		skipWithoutBrowser(t, fmt.Sprintf("browser failed to start: %v", err))
	}
	if err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{Source: errorRecorder})
		return err
	})); err != nil {
		t.Fatal(err)
	}
	return ctx
}

const errorRecorder = `window.__pageErrors = [];
addEventListener("error", (e) => window.__pageErrors.push("error: " + (e.message || e.type) + " " + (e.filename || "") + ":" + (e.lineno || "")), true);
addEventListener("unhandledrejection", (e) => window.__pageErrors.push("rejection: " + (e.reason && e.reason.message || e.reason)));
document.addEventListener("securitypolicyviolation", (e) => window.__pageErrors.push("csp: " + e.violatedDirective + " " + e.blockedURI));`

func pageErrors(ctx context.Context) ([]string, error) {
	return chromedp.Run(ctx, chromedp.Evaluate[[]string](`window.__pageErrors || []`))
}

func viewport(width, height int64, dark bool) chromedp.Action[chromedp.Void] {
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		metrics := emulation.SetDeviceMetricsOverrideParams{Width: width, Height: height, DeviceScaleFactor: 1, Mobile: width < 600}
		if _, err := cdp.Call(ctx, target, emulation.SetDeviceMetricsOverride, metrics); err != nil {
			return err
		}
		media := emulation.SetEmulatedMediaParams{Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: scheme}}}
		_, err := cdp.Call(ctx, target, emulation.SetEmulatedMedia, media)
		return err
	})
}

func signIn(ctx context.Context, base string) error {
	return chromedp.Do(ctx,
		chromedp.Navigate(base+"/admin/login"),
		chromedp.WaitVisible(`form[data-login]`),
		chromedp.SendKeys(`#name`, "Organizer"),
		chromedp.SendKeys(`#secret`, apptest.TestAdminSecret),
		chromedp.Click(`form[data-login] button[type=submit]`),
		chromedp.WaitVisible(`.admin-main table`),
	)
}

func signInWithin(ctx context.Context, base string, limit time.Duration) error {
	limited, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if err := signIn(limited, base); err != nil {
		errs, _ := pageErrors(ctx)
		url, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`location.href + " :: " + document.body.innerText.slice(0, 300)`))
		return fmt.Errorf("%w (at %s, page errors %v)", err, url, errs)
	}
	return nil
}

type axeViolation struct {
	ID          string `json:"id"`
	Impact      string `json:"impact"`
	Description string `json:"description"`
	Nodes       []struct {
		Target []any  `json:"target"`
		HTML   string `json:"html"`
	} `json:"nodes"`
}

func runAxe(ctx context.Context) ([]axeViolation, error) {
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](axeSource+";typeof axe === 'object'")); err != nil {
		return nil, err
	}
	script := `axe.run(document, { resultTypes: ["violations"], runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "best-practice"] } }).then(r => JSON.stringify(r.violations))`
	raw, err := chromedp.Run(ctx, chromedp.Evaluate[string](script, chromedp.EvalAwaitPromise))
	if err != nil {
		return nil, err
	}
	var violations []axeViolation
	if err := json.Unmarshal([]byte(raw), &violations); err != nil {
		return nil, err
	}
	return violations, nil
}

func describe(violations []axeViolation) string {
	var b strings.Builder
	for _, v := range violations {
		fmt.Fprintf(&b, "\n  %s (%s): %s", v.ID, v.Impact, v.Description)
		for i, node := range v.Nodes {
			if i == 3 {
				fmt.Fprintf(&b, "\n    … %d more", len(v.Nodes)-3)
				break
			}
			fmt.Fprintf(&b, "\n    %v %s", node.Target, truncate(node.HTML, 140))
		}
	}
	return b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

const browserRequiredEnv = "AGENTMARK_BROWSER_REQUIRED"

func skipWithoutBrowser(t *testing.T, reason string) {
	t.Helper()
	if os.Getenv(browserRequiredEnv) != "" {
		t.Fatal(reason)
	}
	t.Skip(reason)
}
