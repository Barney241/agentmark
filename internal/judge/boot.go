package judge

import (
	"github.com/anthropics/anthropic-sdk-go/option"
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
	Default.Use(anthropicFor(cfg))
	return nil
}

func anthropicFor(cfg config.Config) *Anthropic {
	var opts []option.RequestOption
	if cfg.JudgeBaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.JudgeBaseURL+"/"))
	}
	return NewAnthropic(cfg.AnthropicAPIKey, DefaultBackoff, opts...)
}
