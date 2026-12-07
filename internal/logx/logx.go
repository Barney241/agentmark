package logx

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"

	"github.com/pocketbase/pocketbase/core"
)

var (
	mu      sync.Mutex
	console = newConsole(os.Stderr)
)

func newConsole(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

func SetOutput(w io.Writer) (restore func()) {
	mu.Lock()
	defer mu.Unlock()
	previous := console
	console = newConsole(w)
	return func() {
		mu.Lock()
		defer mu.Unlock()
		console = previous
	}
}

func Info(app core.App, msg string, args ...any)  { log(app, slog.LevelInfo, msg, args...) }
func Warn(app core.App, msg string, args ...any)  { log(app, slog.LevelWarn, msg, args...) }
func Error(app core.App, msg string, args ...any) { log(app, slog.LevelError, msg, args...) }

func log(app core.App, level slog.Level, msg string, args ...any) {
	app.Logger().Log(context.Background(), level, msg, args...)
	mu.Lock()
	logger := console
	mu.Unlock()
	logger.Log(context.Background(), level, msg, args...)
}
