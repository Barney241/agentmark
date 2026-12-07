package cost

import (
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry"
)

type Pricer interface {
	EventCost(modelID string, usage model.Usage) (usd float64, priced bool)
	ContextWindow(modelID string) int
}

var Default = registry.NewSlot[Pricer](EmbeddedTable())
