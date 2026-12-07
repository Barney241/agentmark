package cost

import (
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry"
)

type Pricer interface {
	EventCost(modelID string, usage model.Usage) (usd float64, priced bool)
	ContextWindow(modelID string) int
}

type noopPricer struct{}

func (noopPricer) EventCost(string, model.Usage) (float64, bool) { return 0, false }

func (noopPricer) ContextWindow(string) int { return 0 }

var Default = registry.NewSlot[Pricer](noopPricer{})
