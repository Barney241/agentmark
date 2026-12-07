package grade

import (
	"context"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/taskreg"
)

const (
	BootOrder          = 5
	orphanSweepTimeout = 30 * time.Second
)

func init() {
	boot.Register(boot.Hook{Name: "grade.sandbox", Order: BootOrder, Run: useSandbox})
}

func useSandbox(app core.App) error {
	Default.Use(noopRunner{})
	cfg := config.From(app.Store())
	if !cfg.DockerAvailable {
		return nil
	}
	docker, err := NewDocker(cfg.DockerHost)
	if err != nil {
		logx.Warn(app, "grading sandbox unavailable", "error", err.Error())
		return nil
	}
	docker.Origin = ServerOrigin
	Default.Use(Sandbox{Docker: docker})
	taskreg.Images = ImageProvider{Docker: docker}
	ctx, cancel := context.WithTimeout(context.Background(), orphanSweepTimeout)
	defer cancel()
	removed, err := docker.RemoveOrphans(ctx)
	if err != nil {
		logx.Warn(app, "orphan container sweep failed", "error", err.Error())
		return nil
	}
	if removed > 0 {
		logx.Info(app, "removed orphan grading containers", "count", removed)
	}
	return nil
}
