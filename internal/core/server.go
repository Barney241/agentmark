package core

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase"
	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/registry/routes"
	_ "github.com/Barney241/agentmark/migrations"
)

const (
	AdminDisabledPrefix = "admin disabled: "
	JudgeDisabledLine   = "judge disabled: no ANTHROPIC_API_KEY configured"
	GradingDisabledLine = "grading disabled: no docker"
	DockerReachableLine = "docker reachable"
	MinCLI              = "0.1.0"
	DefaultDataDir      = "pb_data"
	dockerProbeWait     = 2 * time.Second
)

func NewServer(version string, getenv config.Getenv, args []string) (*pocketbase.PocketBase, error) {
	app := pocketbase.NewWithConfig(pocketbase.Config{DefaultDataDir: DefaultDataDir, HideStartBanner: false})
	app.RootCmd.Use = "agentmarkd"
	app.RootCmd.Short = "agentmark server"
	app.RootCmd.Version = version
	app.RootCmd.SetVersionTemplate("{{.Version}}\n")
	app.RootCmd.AddCommand(newPackCommand())

	var cfg config.Config
	if servesHTTP(args) {
		loaded, err := config.LoadConfig(getenv)
		if err != nil {
			return nil, err
		}
		cfg = loaded
	}
	cfg.Version = version

	app.OnServe().BindFunc(func(e *pbcore.ServeEvent) error {
		if err := Configure(e, cfg); err != nil {
			return err
		}
		return e.Next()
	})
	return app, nil
}

func servesHTTP(args []string) bool {
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			return arg == "serve"
		}
	}
	return false
}

func Configure(e *pbcore.ServeEvent, cfg config.Config) error {
	app := e.App
	cfg.DockerAvailable = dockerReachable(cfg.DockerHost)
	config.Put(app.Store(), cfg)
	if err := ApplySettings(app, cfg); err != nil {
		return err
	}
	logStatus(app, cfg)
	if !cfg.PBAdminUI {
		e.Router.BindFunc(hidePBAdminUI)
	}
	routes.Limit(routes.Participant, TokenLimiter(DefaultTokenLimit, time.Minute))
	routes.Limit(routes.MCP, TokenLimiter(DefaultTokenLimit, time.Minute))
	routes.Mount(e.Router)
	return boot.RunAll(app)
}

func logStatus(app pbcore.App, cfg config.Config) {
	if cfg.AdminEnabled() {
		logx.Info(app, "admin enabled")
	} else {
		logx.Error(app, AdminDisabledPrefix+cfg.AdminProblem)
	}
	if cfg.JudgeEnabled() {
		logx.Info(app, "judge enabled")
	} else {
		logx.Warn(app, JudgeDisabledLine)
	}
	if cfg.DockerAvailable {
		logx.Info(app, DockerReachableLine, "host", cfg.DockerHost)
	} else {
		logx.Warn(app, GradingDisabledLine)
	}
}

func hidePBAdminUI(e *pbcore.RequestEvent) error {
	if path := e.Request.URL.Path; path == "/_" || strings.HasPrefix(path, "/_/") {
		return e.JSON(http.StatusNotFound, map[string]string{"error": "not_found", "message": "not found"})
	}
	return e.Next()
}

func dockerReachable(host string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), dockerProbeWait)
	defer cancel()
	return PingDocker(ctx, host) == nil
}
