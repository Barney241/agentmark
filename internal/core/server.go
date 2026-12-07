package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/apis"
	pbcore "github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/registry/servercmd"
	_ "github.com/Barney241/agentmark/migrations"
	"github.com/spf13/cobra"
)

const (
	AdminDisabledPrefix = "admin view disabled: "
	UntrustedProxyLine  = "AGENTMARK_TRUSTED_PROXY_HEADERS is unset: behind a reverse proxy, rate limits see one client"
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
	for _, cmd := range servercmd.All() {
		app.RootCmd.AddCommand(cmd.New(app))
	}

	var cfg config.Config
	loaded := false
	if servesHTTP(app.RootCmd, args) {
		parsed, err := config.LoadConfig(getenv)
		if err != nil {
			return nil, err
		}
		cfg, loaded = parsed, true
	}

	app.OnServe().BindFunc(func(e *pbcore.ServeEvent) error {
		if !loaded {
			parsed, err := config.LoadConfig(getenv)
			if err != nil {
				return err
			}
			cfg, loaded = parsed, true
		}
		cfg.Version = version
		if err := Configure(e, cfg); err != nil {
			return err
		}
		return e.Next()
	})
	return app, nil
}

func servesHTTP(root *cobra.Command, args []string) bool {
	return commandName(root, args) == "serve"
}

func commandName(root *cobra.Command, args []string) string {
	flags := root.PersistentFlags()
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
		name := strings.TrimLeft(arg, "-")
		if strings.Contains(name, "=") {
			continue
		}
		flag := flags.Lookup(name)
		if flag == nil && len(name) == 1 {
			flag = flags.ShorthandLookup(name)
		}
		if flag == nil || flag.NoOptDefVal == "" {
			i++
		}
	}
	return ""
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
	e.Router.BindFunc(scrubAdminQuery)
	e.Router.Bind(&hook.Handler[*pbcore.RequestEvent]{Func: explainRateLimit, Priority: apis.DefaultRateLimitMiddlewarePriority - 1})
	if !cfg.AdminEnabled() {
		e.Router.BindFunc(rejectAdminRoutes)
	}
	routes.Mount(e.Router)
	return boot.RunAll(app)
}

func logStatus(app pbcore.App, cfg config.Config) {
	if cfg.AdminEnabled() {
		logx.Info(app, "admin enabled")
	} else {
		logx.Error(app, AdminDisabledPrefix+cfg.AdminProblem)
	}
	if len(cfg.TrustedProxyHeaders) == 0 {
		logx.Warn(app, UntrustedProxyLine)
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

const adminRoutePrefix = "/api/am/admin/"

func rejectAdminRoutes(e *pbcore.RequestEvent) error {
	if isAdminPath(e.Request.URL.Path) {
		return e.JSON(http.StatusNotFound, map[string]string{"error": "admin_disabled", "message": "admin view is disabled on this server"})
	}
	return e.Next()
}

func scrubAdminQuery(e *pbcore.RequestEvent) error {
	err := e.Next()
	if isAdminPath(e.Request.URL.Path) {
		e.Request.URL.RawQuery = ""
	}
	return err
}

func explainRateLimit(e *pbcore.RequestEvent) error {
	err := e.Next()
	var apiErr *router.ApiError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusTooManyRequests {
		return e.JSON(http.StatusTooManyRequests, map[string]string{"error": "rate_limited", "message": "too many requests"})
	}
	return err
}

func isAdminPath(path string) bool {
	return strings.HasPrefix(path, adminRoutePrefix) || path == "/admin" || strings.HasPrefix(path, "/admin/")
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
