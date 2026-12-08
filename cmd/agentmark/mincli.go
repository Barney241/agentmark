package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

func requireSupportedCLI(ctx context.Context, env *clicmd.Env) error {
	if env.Server == "" {
		return nil
	}
	remote, err := fetchServerVersion(ctx, env.Server)
	if err != nil {
		return nil
	}
	return remote.supports(env.Version)
}

func (v serverVersion) supports(cli string) error {
	if olderThan(cli, v.MinCLI) {
		return fmt.Errorf("agentmark %s is too old for this server; rerun the install command", strings.TrimPrefix(cli, "v"))
	}
	return nil
}
