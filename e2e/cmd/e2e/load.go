package main

import (
	"context"
	"flag"
	"fmt"
	"path/filepath"
	"time"

	"github.com/Barney241/agentmark/e2e/harness"
	"github.com/Barney241/agentmark/internal/packtest"
)

func init() {
	register("load", "realtime board load: N SSE subscribers on board_rows while live deltas update a row; prints p50/p95 delivery latency", runLoad)
}

func runLoad(ctx context.Context, args []string) error {
	flags := newFlags("load")
	subscribers := flags.Int("subscribers", 200, "SSE subscribers on board_rows")
	updates := flags.Int("updates", 20, "board row updates (one live delta each)")
	interval := flags.Duration("interval", 1500*time.Millisecond, "time between updates (live deltas are limited to 60 per minute)")
	procs := flags.Int("gomaxprocs", 2, "GOMAXPROCS for agentmarkd, standing in for a 2-vCPU host")
	target := flags.Duration("target", harness.DefaultLoadTarget, "p95 delivery latency the spec allows")
	keep := flags.Bool("keep", false, "keep the work dir")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *subscribers < 1 || *updates < 1 {
		return flag.ErrHelp
	}
	logf("building agentmarkd and agentmark")
	cfg, cleanup, err := harness.Prepare(ctx, packtest.RepoRoot(), filepath.Join(packtest.RepoRoot(), "examples", "tasks"), *keep)
	if err != nil {
		return err
	}
	defer cleanup()
	result, err := harness.LoadBoard(ctx, cfg, harness.LoadConfig{Subscribers: *subscribers, Updates: *updates, Interval: *interval, GOMAXPROCS: *procs}, packtest.ExampleTaskID)
	if err != nil {
		return err
	}
	fmt.Println("== realtime load ==")
	fmt.Printf("host %s (%d threads); agentmarkd GOMAXPROCS=%d\n", result.HostCPU, result.HostThreads, result.GOMAXPROCS)
	fmt.Printf("%d subscribers connected in %s; %d updates\n", result.Subscribers, result.Connect.Round(time.Millisecond), result.Updates)
	fmt.Printf("delivered %d of %d (missed %d)\n", result.Delivered, result.Expected(), result.Missed)
	fmt.Printf("latency p50 %s  p95 %s  max %s\n", result.P50.Round(time.Millisecond), result.P95.Round(time.Millisecond), result.Max.Round(time.Millisecond))
	if result.Missed > 0 || result.P95 > *target {
		return fmt.Errorf("realtime load misses the spec: p95 %s (target %s), %d missed", result.P95, *target, result.Missed)
	}
	fmt.Println("PASS")
	return nil
}
