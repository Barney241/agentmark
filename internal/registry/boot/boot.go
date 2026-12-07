package boot

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry"
)

type Hook struct {
	Name  string
	Order int
	Run   func(app core.App) error
}

var hooks = registry.New[Hook]("boot hook")

func Register(hook Hook) { hooks.Register(hook.Name, hook) }

func Unregister(name string) { hooks.Unregister(name) }

func All() []Hook {
	keys := hooks.Keys()
	all := make([]Hook, 0, len(keys))
	for _, key := range keys {
		hook, _ := hooks.Get(key)
		all = append(all, hook)
	}
	for i := 1; i < len(all); i++ {
		for j := i; j > 0 && all[j].Order < all[j-1].Order; j-- {
			all[j], all[j-1] = all[j-1], all[j]
		}
	}
	return all
}

func RunAll(app core.App) error {
	for _, hook := range All() {
		if err := hook.Run(app); err != nil {
			return err
		}
	}
	return nil
}
