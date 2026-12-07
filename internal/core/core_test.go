package core_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pocketbase/pocketbase/apis"
	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/core"

	"github.com/Barney241/agentmark/internal/apptest"
)

func TestRateLimitRulesAndTrustedProxy(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_TRUSTED_PROXY_HEADERS": "X-Forwarded-For"}))
	settings := app.Settings()
	if !settings.RateLimits.Enabled {
		t.Fatal("rate limits disabled")
	}
	want := map[string]int{"POST /api/am/join": 60, "POST /api/am/link/claim": 20, "POST /api/am/admin/login": 10}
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
