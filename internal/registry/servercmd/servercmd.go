package servercmd

import (
	"github.com/pocketbase/pocketbase/core"
	"github.com/spf13/cobra"

	"github.com/Barney241/agentmark/internal/registry"
)

type Command struct {
	Name string
	New  func(app core.App) *cobra.Command
}

var commands = registry.New[Command]("server command")

func Register(cmd Command) { commands.Register(cmd.Name, cmd) }

func Unregister(name string) { commands.Unregister(name) }

func All() []Command {
	keys := commands.Keys()
	all := make([]Command, 0, len(keys))
	for _, key := range keys {
		cmd, _ := commands.Get(key)
		all = append(all, cmd)
	}
	return all
}
