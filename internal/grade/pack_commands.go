package grade

import (
	"context"
	"fmt"
	"io"

	"github.com/Barney241/agentmark/internal/registry"
	"github.com/Barney241/agentmark/internal/registry/packcmd"
)

func init() {
	packcmd.Register(packcmd.Command{Name: "validate", Usage: "validate <dir>", Summary: "Validate a task pack through the grading sandbox", Run: notImplemented("validate")})
	packcmd.Register(packcmd.Command{Name: "calibrate", Usage: "calibrate <dir>/<id>", Summary: "Run blind calibration trials for a task", Run: notImplemented("calibrate")})
}

func notImplemented(name string) func(context.Context, io.Writer, []string) error {
	return func(context.Context, io.Writer, []string) error {
		return fmt.Errorf("pack %s: %w", name, registry.ErrNotImplemented)
	}
}
