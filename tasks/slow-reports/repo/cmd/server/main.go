package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ledgerly/internal/api"
	"ledgerly/internal/customers"
	"ledgerly/internal/reports"
	"ledgerly/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	account := flag.String("seed-account", "acme-wholesale", "account to fill with demo data")
	invoices := flag.Int("seed-invoices", 20_000, "number of demo invoices")
	customerCount := flag.Int("seed-customers", 1_200, "number of demo customers")
	latency := flag.Duration("query-latency", 600*time.Microsecond, "simulated database round trip per query")
	flag.Parse()

	memory := store.NewMemory(store.WithLatency(*latency))
	store.Seed(memory, store.SeedOptions{
		AccountID: *account,
		Customers: *customerCount,
		Invoices:  *invoices,
		Start:     time.Now().UTC().Truncate(24 * time.Hour),
		Seed:      42,
	})

	server := &http.Server{
		Addr:              *addr,
		Handler:           api.NewServer(reports.NewService(memory, nil), customers.NewService(memory)),
		ReadHeaderTimeout: 5 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()
	slog.Info("ledgerly api listening", "addr", *addr, "account", *account, "invoices", *invoices)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
