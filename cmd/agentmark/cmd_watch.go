package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

const (
	defaultWatchInterval = 15 * time.Second
	maxWatchBackoff      = 2 * time.Minute
	minDeltaBytes        = 64 << 10
)

func init() {
	clicmd.Register(clicmd.Command{Name: "watch", Summary: "Stream live metrics to the server while you work", Run: runWatch})
}

type watchOptions struct {
	yes         bool
	once        bool
	interval    time.Duration
	dir         string
	transcripts multiFlag
}

func parseWatch(env *clicmd.Env, args []string) (watchOptions, error) {
	opts := watchOptions{}
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	fs.BoolVar(&opts.yes, "yes", false, "skip the opt-in question")
	fs.BoolVar(&opts.once, "once", false, "send one round of deltas and exit")
	fs.DurationVar(&opts.interval, "interval", defaultWatchInterval, "time between deltas")
	fs.StringVar(&opts.dir, "dir", "", "session or task dir (default: current dir)")
	fs.Var(&opts.transcripts, "transcripts", "extra transcript dir (repeatable)")
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	if opts.interval < time.Second {
		return opts, errors.New("--interval must be at least 1s")
	}
	return opts, nil
}

type taskStream struct {
	cursor   map[string]int64
	stopped  bool
	maxBytes int
	notes    map[string]bool
}

func (s *taskStream) noteOnce(env *clicmd.Env, key, message string) {
	if s.notes[key] {
		return
	}
	s.notes[key] = true
	fmt.Fprintln(env.Stdout, message)
}

type watcher struct {
	env        *clicmd.Env
	client     *client.Client
	opts       watchOptions
	base       string
	streams    map[string]*taskStream
	interrupts map[string]bool
}

func runWatch(ctx context.Context, env *clicmd.Env, args []string) error {
	opts, err := parseWatch(env, args)
	if err != nil {
		return err
	}
	c, err := authedClient(env)
	if err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, client.WatchExplanation)
	if !opts.yes {
		ok, err := newPrompter(env).confirm(client.WatchConsentPrompt)
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(env.Stdout, "Not streaming. Nothing uploaded.")
			return nil
		}
	}
	base := opts.dir
	if base == "" {
		if base, err = os.Getwd(); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	w := &watcher{env: env, client: c, opts: opts, base: base, streams: map[string]*taskStream{}, interrupts: map[string]bool{}}
	fmt.Fprintln(env.Stdout, "Watching. Ctrl-C stops.")
	return w.loop(ctx)
}

func (w *watcher) loop(ctx context.Context) error {
	delay := w.opts.interval
	for {
		done, healthy, err := w.tick(ctx)
		if err != nil || done || w.opts.once {
			return err
		}
		if healthy {
			delay = w.opts.interval
		} else {
			delay = min(delay*2, maxWatchBackoff)
			fmt.Fprintf(w.env.Stdout, "Retrying in %s; unsent events stay buffered from the last acknowledged cursor.\n", delay)
		}
		select {
		case <-ctx.Done():
			fmt.Fprintln(w.env.Stdout, "Stopped watching.")
			return nil
		case <-time.After(delay):
		}
	}
}

func (w *watcher) tick(ctx context.Context) (bool, bool, error) {
	status, err := w.client.Status(ctx)
	if client.Revoked(err) {
		return true, false, errRevoked
	}
	if err != nil {
		fmt.Fprintf(w.env.Stdout, "Server unreachable (%v).\n", err)
		return false, false, nil
	}
	fmt.Fprintf(w.env.Stdout, "[%s] %s left on the server clock\n", time.Now().Format("15:04:05"), formatRemaining(status.Remaining()))
	w.showInterrupts(status)
	healthy, active := true, 0
	for _, task := range status.Tasks {
		stream := w.stream(task.AssignmentTaskID)
		if stream.stopped {
			continue
		}
		if task.Submitted() || task.Status == "expired" {
			stream.stopped = true
			fmt.Fprintf(w.env.Stdout, "%d-%s is %s; no longer streaming it.\n", task.Position, task.TaskID, task.Status)
			continue
		}
		active++
		if ok := w.streamTask(ctx, status, task, stream); !ok {
			healthy = false
		}
	}
	if active == 0 {
		fmt.Fprintln(w.env.Stdout, "Nothing left to stream.")
		return true, healthy, nil
	}
	return false, healthy, nil
}

func (w *watcher) stream(assignmentID string) *taskStream {
	stream, ok := w.streams[assignmentID]
	if !ok {
		stream = &taskStream{maxBytes: client.DefaultDeltaBytes, notes: map[string]bool{}}
		w.streams[assignmentID] = stream
	}
	return stream
}

func (w *watcher) showInterrupts(status client.Status) {
	for _, task := range status.Tasks {
		if task.Interrupt == nil || w.interrupts[task.AssignmentTaskID] {
			continue
		}
		w.interrupts[task.AssignmentTaskID] = true
		fmt.Fprintf(w.env.Stdout, "\nUpdate on %d-%s (%s):\n%s\n\n", task.Position, task.TaskID, task.Interrupt.At.Local().Format("15:04"), task.Interrupt.Text)
	}
}

func (w *watcher) localTask(ctx context.Context, task client.StatusTask) (client.LocalTask, bool) {
	if local, ok := client.FindLocalTask(ctx, w.base); ok && local.Meta.AssignmentTaskID == task.AssignmentTaskID {
		return local, true
	}
	dir, ok := client.LocateTaskDir(ctx, w.base, task)
	if !ok {
		return client.LocalTask{}, false
	}
	return client.FindLocalTask(ctx, dir)
}

func (w *watcher) streamTask(ctx context.Context, status client.Status, task client.StatusTask, stream *taskStream) bool {
	label := fmt.Sprintf("%d-%s", task.Position, task.TaskID)
	local, ok := w.localTask(ctx, task)
	if !ok {
		stream.noteOnce(w.env, "missing", fmt.Sprintf("%s: task dir not found from %s; skipping it (use --dir).", label, w.base))
		return true
	}
	trajectory, err := client.BuildTrajectory(ctx, client.TrajectoryInput{
		Task: local, StartedAt: status.StartedAt, Now: time.Now(), ExtraRoots: w.opts.transcripts,
		OtherTasks: otherTaskRefs(ctx, status, task, w.base), RedactExtra: w.env.Config.RedactExtra,
	})
	if err != nil {
		fmt.Fprintf(w.env.Stdout, "%s: %v\n", label, err)
		return false
	}
	for attempt := 0; attempt < 2; attempt++ {
		delta := client.PendingDelta(trajectory, stream.cursor, stream.maxBytes)
		result, err := w.client.Live(ctx, task.AssignmentTaskID, delta)
		var mismatch *client.CursorMismatch
		switch {
		case errors.As(err, &mismatch):
			stream.cursor = mismatch.Cursor
			continue
		case client.IsCode(err, client.CodeAlreadySubmitted) || client.IsCode(err, client.CodeDeadlinePassed):
			stream.stopped = true
			fmt.Fprintf(w.env.Stdout, "%s: the server stopped accepting deltas (%v); no longer streaming it.\n", label, err)
			return true
		case statusIs(err, http.StatusRequestEntityTooLarge):
			stream.maxBytes = max(stream.maxBytes/2, minDeltaBytes)
			fmt.Fprintf(w.env.Stdout, "%s: delta too large; sending smaller ones.\n", label)
			return false
		case err != nil:
			fmt.Fprintf(w.env.Stdout, "%s: delta not sent (%v).\n", label, err)
			return false
		}
		stream.cursor = result.Cursor
		fmt.Fprintf(w.env.Stdout, "%s: +%d events · $%.2f live · %s\n", label, len(delta.Events), result.Live.CostUSD, activeAgents(result.Live.ActiveAgents))
		if delta.Omitted > 0 {
			fmt.Fprintf(w.env.Stdout, "%s: %s\n", label, omittedEvents(delta.Omitted))
		}
		return true
	}
	return false
}

func statusIs(err error, status int) bool {
	var apiErr *client.APIError
	return errors.As(err, &apiErr) && apiErr.Status == status
}

func omittedEvents(n int) string {
	if n == 1 {
		return "1 event was too large to stream and was sent without its content; submit uploads it in full."
	}
	return fmt.Sprintf("%d events were too large to stream and were sent without their content; submit uploads them in full.", n)
}

func activeAgents(n int) string {
	if n == 1 {
		return "1 active agent"
	}
	return fmt.Sprintf("%d active agents", n)
}
