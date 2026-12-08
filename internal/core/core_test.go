package core_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/apis"
	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/core"
	"github.com/Barney241/agentmark/internal/install"

	"github.com/Barney241/agentmark/internal/apptest"
)

func TestRateLimitRulesAndTrustedProxy(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_TRUSTED_PROXY_HEADERS": "X-Forwarded-For"}))
	settings := app.Settings()
	if !settings.RateLimits.Enabled {
		t.Fatal("rate limits disabled")
	}
	want := map[string]int{"POST /api/am/join": 60, "POST /api/am/link/claim": 20, "POST /api/am/admin/login": 10, "GET /signin/": 60, "POST /api/am/web/pairing": 120}
	for _, rule := range settings.RateLimits.Rules {
		if rule.Label == "/api/" {
			t.Errorf("blanket per-IP /api/ rule is still present")
		}
		if max, ok := want[rule.Label]; ok {
			if rule.MaxRequests != max || rule.Duration != 60 {
				t.Errorf("%s = %d/%ds", rule.Label, rule.MaxRequests, rule.Duration)
			}
			delete(want, rule.Label)
		}
	}
	if len(want) > 0 {
		t.Errorf("missing rules: %v", want)
	}
	if headers := settings.TrustedProxy.Headers; len(headers) != 1 || headers[0] != "X-Forwarded-For" {
		t.Errorf("trusted proxy headers = %v", headers)
	}
}

func TestApplySettingsTwiceKeepsOneRulePerLabel(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	cfg := config.From(app.Store())
	if err := core.ApplySettings(app, cfg); err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, rule := range app.Settings().RateLimits.Rules {
		seen[rule.Label]++
		if seen[rule.Label] > 1 {
			t.Errorf("duplicate rate limit rule %q", rule.Label)
		}
	}
}

func TestPocketBaseRateLimitAnswersRateLimited(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	var last *httptest.ResponseRecorder
	for range 21 {
		last = app.Do(http.MethodPost, "/api/am/link/claim", `{"code":"AAAA-BBBB"}`, map[string]string{"Content-Type": "application/json"})
	}
	if last.Code != http.StatusTooManyRequests || !strings.Contains(last.Body.String(), `"rate_limited"`) {
		t.Fatalf("21st link claim = %d %s", last.Code, last.Body.String())
	}
}

func TestPBAdminUIOff(t *testing.T) {
	for _, tc := range []struct {
		setting string
		want    int
	}{{"on", http.StatusOK}, {"off", http.StatusNotFound}} {
		app := apptest.New(t, apptest.Config(t, nil))
		router, err := apis.NewRouter(app)
		if err != nil {
			t.Fatal(err)
		}
		router.GET("/_/{path...}", func(e *pbcore.RequestEvent) error { return e.String(http.StatusOK, "ui") })
		if err := core.Configure(&pbcore.ServeEvent{App: app, Router: router}, apptest.Config(t, map[string]string{"AGENTMARK_PB_ADMIN_UI": tc.setting})); err != nil {
			t.Fatal(err)
		}
		mux, err := router.BuildMux()
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_/", nil))
		if rec.Code != tc.want {
			t.Errorf("AGENTMARK_PB_ADMIN_UI=%s: /_/ = %d, want %d", tc.setting, rec.Code, tc.want)
		}
	}
}

func TestVersionEndpoint(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	rec := app.Do(http.MethodGet, "/api/am/version", "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() == "" {
		t.Fatalf("version: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAdminRoutesAreHiddenWhenAdminIsDisabled(t *testing.T) {
	disabled := apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_ADMIN_SECRET": ""}))
	for _, target := range []string{"/api/am/admin/flags", "/api/am/admin/tasks/sync", "/admin", "/admin/login"} {
		method := http.MethodGet
		if strings.HasSuffix(target, "sync") {
			method = http.MethodPost
		}
		rec := disabled.Do(method, target, "", nil)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "admin_disabled") {
			t.Errorf("%s with admin disabled = %d %s", target, rec.Code, rec.Body.String())
		}
	}
	enabled := apptest.New(t, apptest.Config(t, nil))
	if rec := enabled.Do(http.MethodGet, "/api/am/admin/flags", "", nil); rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "admin_login_required") {
		t.Errorf("admin enabled without a session cookie = %d %s", rec.Code, rec.Body.String())
	}
}

func TestPublicURLIsRequiredWheneverServeRuns(t *testing.T) {
	empty := func(string) string { return "" }
	for _, args := range [][]string{{"serve"}, {"--dir", t.TempDir(), "serve"}, {"serve", "--http", "0.0.0.0:8090"}, {"--dev", "serve"}, {"--dir=x", "serve"}, {"--http", "127.0.0.1:0", "serve"}, {"--origins", "x", "serve"}} {
		if _, err := core.NewServer("test", empty, args); !errors.Is(err, config.ErrPublicURLRequired) {
			t.Errorf("args %v: err = %v", args, err)
		}
	}
	for _, args := range [][]string{{"--version"}, {"pack", "validate"}, {"superuser", "upsert", "a@b.c", "pw"}} {
		if _, err := core.NewServer("test", empty, args); err != nil {
			t.Errorf("args %v: err = %v", args, err)
		}
	}
}

func TestVersionReleaseTagMatchesInstallScript(t *testing.T) {
	cases := []struct {
		releaseTag, version, want string
	}{
		{"", "0.3.0", "v0.3.0"},
		{"v0.4.0", "0.3.0", "v0.4.0"},
		{"", "dev", install.LatestRelease},
		{"", "0.3.1-snapshot", install.LatestRelease},
	}
	for _, c := range cases {
		cfg := apptest.Config(t, map[string]string{"AGENTMARK_RELEASE_TAG": c.releaseTag})
		cfg.Version = c.version
		app := apptest.New(t, cfg)
		var body core.VersionResponse
		rec := app.Do(http.MethodGet, "/api/am/version", "", nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("version: %d %s", rec.Code, rec.Body.String())
		}
		script := app.Do(http.MethodGet, install.Path, "", nil).Body.String()
		if body.ReleaseTag != c.want || !strings.Contains(script, "AGENTMARK_RELEASE='"+c.want+"'\n") {
			t.Errorf("tag %q version %q: release_tag %q, want %q in both", c.releaseTag, c.version, body.ReleaseTag, c.want)
		}
	}
}
