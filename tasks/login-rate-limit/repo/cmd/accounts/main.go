package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/acmehq/accounts/internal/clock"
	"github.com/acmehq/accounts/internal/httpapi"
	"github.com/acmehq/accounts/internal/password"
	"github.com/acmehq/accounts/internal/session"
	"github.com/acmehq/accounts/internal/users"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("accounts exited", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	systemClock := clock.System{}
	store := users.NewStore(password.NewHasher())
	if err := seedDemoUsers(store, systemClock.Now()); err != nil {
		return err
	}
	server := httpapi.New(httpapi.Config{
		Users:    store,
		Sessions: session.NewManager(systemClock, 12*time.Hour),
		Clock:    systemClock,
		Logger:   logger,
	})

	httpServer := &http.Server{
		Addr:              envOr("ACCOUNTS_ADDR", ":8080"),
		Handler:           server,
		ReadHeaderTimeout: 5 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		httpServer.Shutdown(shutdownCtx)
	}()
	logger.Info("accounts listening", "addr", httpServer.Addr)
	if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func seedDemoUsers(store *users.Store, now time.Time) error {
	if os.Getenv("ACCOUNTS_SEED_DEMO") != "1" {
		return nil
	}
	demo := []struct{ username, name, password string }{
		{"alice", "Alice Moreau", "wonderland-42"},
		{"bob", "Bob Okafor", "builder-of-things"},
	}
	for _, entry := range demo {
		if _, err := store.Create(entry.username, entry.name, entry.password, now); err != nil {
			return err
		}
	}
	return nil
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
