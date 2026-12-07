package clicmd

import (
	"context"
	"io"

	"github.com/Barney241/agentmark/internal/cliconfig"
	"github.com/Barney241/agentmark/internal/registry"
)

type Env struct {
	Version    string
	Server     string
	Config     *cliconfig.Config
	ConfigPath string
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
}

type Command struct {
	Name    string
	Summary string
	Run     func(ctx context.Context, env *Env, args []string) error
}

var commands = registry.New[Command]("cli command")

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
