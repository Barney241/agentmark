package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"

	"github.com/Barney241/agentmark/internal/cost"
)

func init() {
	m.Register(cost.SeedPrices, func(app core.App) error { return nil })
}
