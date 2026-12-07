package flagprov

import (
	"context"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry"
)

type Filter struct {
	Session string
	Kind    model.FlagKind
	Status  model.FlagStatus
}

type Provider struct {
	Kind      model.FlagKind
	Extras    func(ctx context.Context, app core.App, filter Filter) (map[string]any, error)
	Dismissed func(ctx context.Context, app core.App, flag *core.Record) error
}

var providers = registry.New[Provider]("flag provider")

func Register(provider Provider) { providers.Register(string(provider.Kind), provider) }

func Unregister(kind model.FlagKind) { providers.Unregister(string(kind)) }

func Lookup(kind model.FlagKind) (Provider, bool) { return providers.Get(string(kind)) }

func All() []Provider {
	keys := providers.Keys()
	all := make([]Provider, 0, len(keys))
	for _, key := range keys {
		provider, _ := providers.Get(key)
		all = append(all, provider)
	}
	return all
}
