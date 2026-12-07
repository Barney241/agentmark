//go:build dev

package web

import (
	"fmt"
	"os"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/spf13/cobra"

	"github.com/Barney241/agentmark/internal/registry/servercmd"
	"github.com/Barney241/agentmark/internal/web/devfixtures"
	"github.com/Barney241/agentmark/internal/web/devseed"
)

func init() {
	servercmd.Register(servercmd.Command{Name: "dev", New: newDevCommand})
	if os.Getenv(devfixtures.EnvVar) == "1" {
		devfixtures.Enable()
	}
}

func newDevCommand(app core.App) *cobra.Command {
	dev := &cobra.Command{Use: "dev", Short: "Development helpers (dev builds only)"}
	dev.AddCommand(&cobra.Command{
		Use:   "seed",
		Short: "Fill the database with a demo workshop, a closed session and a private one",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := app.RunAllMigrations(); err != nil {
				return err
			}
			result, err := devseed.Seed(app, time.Now())
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "seeded %s (open, %d rows across sessions), %s (closed), %s (private)\n", devseed.WorkshopCode, len(result.BoardRows), devseed.ClosedCode, devseed.PrivateCode)
			fmt.Fprintf(out, "board:  /s/%s\nreport: /r/%s\ndeleted report: /r/%s\n", devseed.WorkshopCode, devseed.AdaReportSlug, devseed.DeletedSlug)
			return nil
		},
	})
	return dev
}
