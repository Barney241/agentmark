package core

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Barney241/agentmark/internal/registry/packcmd"
)

func newPackCommand() *cobra.Command {
	pack := &cobra.Command{
		Use:   "pack <command>",
		Short: "Task pack tools (" + strings.Join(packNames(), ", ") + ")",
	}
	for _, sub := range packcmd.All() {
		pack.AddCommand(&cobra.Command{
			Use:                sub.Usage,
			Short:              sub.Summary,
			DisableFlagParsing: true,
			SilenceUsage:       true,
			RunE: func(cmd *cobra.Command, args []string) error {
				return sub.Run(cmd.Context(), cmd.OutOrStdout(), args)
			},
		})
	}
	pack.RunE = func(cmd *cobra.Command, args []string) error {
		return fmt.Errorf("unknown pack command; available: %s", strings.Join(packNames(), ", "))
	}
	return pack
}

func packNames() []string {
	var names []string
	for _, sub := range packcmd.All() {
		names = append(names, sub.Name)
	}
	return names
}
