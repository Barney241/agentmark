package core

import (
	"strings"

	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
)

const (
	minute             = 60
	pbBlanketAPILabel  = "/api/"
	agentmarkRulesPath = "/api/am/"
)

var IPRateLimits = []pbcore.RateLimitRule{
	{Label: "POST /api/am/join", Duration: minute, MaxRequests: 60},
	{Label: "POST /api/am/link/claim", Duration: minute, MaxRequests: 20},
	{Label: "POST /api/am/admin/login", Duration: minute, MaxRequests: 10},
	{Label: "GET /signin/", Duration: minute, MaxRequests: 60},
	{Label: "POST /api/am/web/pairing", Duration: minute, MaxRequests: 120},
}

func ApplySettings(app pbcore.App, cfg config.Config) error {
	settings := app.Settings()
	settings.TrustedProxy.Headers = cfg.TrustedProxyHeaders
	settings.TrustedProxy.UseLeftmostIP = false

	rules := make([]pbcore.RateLimitRule, 0, len(settings.RateLimits.Rules)+len(IPRateLimits))
	for _, existing := range settings.RateLimits.Rules {
		if existing.Label == pbBlanketAPILabel || strings.Contains(existing.Label, agentmarkRulesPath) || ownedLabel(existing.Label) {
			continue
		}
		rules = append(rules, existing)
	}
	settings.RateLimits.Rules = append(rules, IPRateLimits...)
	settings.RateLimits.Enabled = true
	return app.Save(settings)
}

func ownedLabel(label string) bool {
	for _, rule := range IPRateLimits {
		if rule.Label == label {
			return true
		}
	}
	return false
}
