package discover

import (
	"context"
	"time"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry"
)

type Query struct {
	RootCommit  string
	TaskToken   string
	WindowStart time.Time
	WindowEnd   time.Time
	ExtraRoots  []string
}

type Match struct {
	Path      string
	Provider  string
	SessionID string
	Parent    string
	Method    model.MatchMethod
}

type Finder interface {
	Find(ctx context.Context, query Query) ([]Match, error)
}

type noopFinder struct{}

func (noopFinder) Find(context.Context, Query) ([]Match, error) { return nil, nil }

var Default = registry.NewSlot[Finder](noopFinder{})
