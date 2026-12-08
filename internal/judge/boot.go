package judge

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/registry/boot"
)

const BootOrder = 6

func init() {
	boot.Register(boot.Hook{Name: "judge.client", Order: BootOrder, Run: useClient})
}

func useClient(app core.App) error {
	cfg := config.From(app.Store())
	if !cfg.JudgeEnabled() {
		Default.Use(Disabled())
		return nil
	}
	Default.Use(NewAnthropic(cfg.AnthropicAPIKey, DefaultBackoff))
	return nil
}
