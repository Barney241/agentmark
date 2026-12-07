package packcmd

import (
	"context"
	"io"

	"github.com/Barney241/agentmark/internal/registry"
)

type Command struct {
	Name    string
	Usage   string
	Summary string
	Run     func(ctx context.Context, out io.Writer, args []string) error
}

var commands = registry.New[Command]("pack command")

func Register(cmd Command) { commands.Register(cmd.Name, cmd) }

func Unregister(name string) { commands.Unregister(name) }

func Lookup(name string) (Command, bool) { return commands.Get(name) }

func All() []Command {
	keys := commands.Keys()
	all := make([]Command, 0, len(keys))
	for _, key := range keys {
		cmd, _ := commands.Get(key)
		all = append(all, cmd)
	}
	return all
}
