package discover

import (
	"context"
	"time"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry"
	"github.com/Barney241/agentmark/internal/transcript"
)

type TaskRef struct {
	ID         string
	RootCommit string
	Token      string
	Dir        string
}

type Query struct {
	RootCommit  string
	TaskToken   string
	WindowStart time.Time
	WindowEnd   time.Time
	ExtraRoots  []string
	TaskID      string
	TaskDir     string
	OtherTasks  []TaskRef
}

type Match struct {
	Path      string
	Provider  string
	SessionID string
	Parent    string
	Method    model.MatchMethod
	Subagent  bool
	Tasks     []string
	Session   *transcript.Session `json:"-"`
}

type Finder interface {
	Find(ctx context.Context, query Query) ([]Match, error)
}

func (q Query) target() TaskRef {
	return TaskRef{ID: q.TaskID, RootCommit: q.RootCommit, Token: q.TaskToken, Dir: q.TaskDir}
}

func (q Query) tasks() []TaskRef {
	tasks := []TaskRef{q.target()}
	for _, other := range q.OtherTasks {
		if other.ID != q.TaskID {
			tasks = append(tasks, other)
		}
	}
	return tasks
}

var Default = registry.NewSlot[Finder](NewScanner())
