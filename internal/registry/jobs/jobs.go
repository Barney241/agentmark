package jobs

import (
	"context"
	"fmt"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry"
)

type Handler func(ctx context.Context, app core.App, job *core.Record) error

var handlers = registry.New[Handler]("job handler")

func Register(kind model.JobKind, handler Handler) { handlers.Register(string(kind), handler) }

func Unregister(kind model.JobKind) { handlers.Unregister(string(kind)) }

func Lookup(kind model.JobKind) (Handler, bool) { return handlers.Get(string(kind)) }

func Kinds() []string { return handlers.Keys() }

func Dispatch(ctx context.Context, app core.App, job *core.Record) error {
	kind := model.JobKind(job.GetString("kind"))
	handler, ok := Lookup(kind)
	if !ok {
		return fmt.Errorf("no handler for job kind %q", kind)
	}
	return handler(ctx, app, job)
}
