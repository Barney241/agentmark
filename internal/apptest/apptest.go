package apptest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/apis"
	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/core"
	_ "github.com/Barney241/agentmark/internal/wire"
)

type App struct {
	pbcore.App
	Config  config.Config
	Handler http.Handler
}

const TestAdminSecret = "apptest-admin-secret-0123456789"

func Config(t testing.TB, env map[string]string) config.Config {
	t.Helper()
	defaults := map[string]string{
		"AGENTMARK_PUBLIC_URL":   "http://localhost:8090",
		"AGENTMARK_TASKS_DIR":    t.TempDir(),
		"AGENTMARK_EXAMPLES_DIR": t.TempDir(),
		"DOCKER_HOST":            "unix:///nonexistent/docker.sock",
		"AGENTMARK_ADMIN_SECRET": TestAdminSecret,
	}
	for key, value := range env {
		defaults[key] = value
	}
	cfg, err := config.LoadConfig(func(key string) string { return defaults[key] })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Version = "test"
	return cfg
}

func New(t testing.TB, cfg config.Config) *App {
	t.Helper()
	app, err := Boot(t.TempDir(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	return app
}

func Boot(dataDir string, cfg config.Config) (*App, error) {
	base := pbcore.NewBaseApp(pbcore.BaseAppConfig{DataDir: dataDir})
	if err := base.Bootstrap(); err != nil {
		return nil, err
	}
	if err := base.RunAllMigrations(); err != nil {
		return nil, err
	}
	router, err := apis.NewRouter(base)
	if err != nil {
		return nil, err
	}
	event := &pbcore.ServeEvent{App: base, Router: router}
	if err := core.Configure(event, cfg); err != nil {
		return nil, err
	}
	mux, err := router.BuildMux()
	if err != nil {
		return nil, err
	}
	return &App{App: base, Config: config.From(base.Store()), Handler: mux}, nil
}

func (a *App) Do(method, target string, body string, headers map[string]string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	a.Handler.ServeHTTP(rec, req)
	return rec
}

func WriteFile(t testing.TB, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
