package harness

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/Barney241/agentmark/e2e/fixture"
)

type Replay struct {
	Fixtures   []*fixture.Fixture
	Tolerance  float64
	Rebaseline string
	TestsOnly  bool
	Log        func(format string, args ...any)
}

func (r *Replay) TaskIDs() []string {
	ids := make([]string, 0, len(r.Fixtures))
	for _, fx := range r.Fixtures {
		ids = append(ids, fx.Meta.TaskID)
	}
	return ids
}

func (r *Replay) fixture(taskID string) (*fixture.Fixture, error) {
	for _, fx := range r.Fixtures {
		if fx.Meta.TaskID == taskID {
			return fx, nil
		}
	}
	return nil, fmt.Errorf("no fixture for %s", taskID)
}

func (r *Replay) Solve(ctx context.Context, s Solving) ([2]string, error) {
	fx, err := r.fixture(s.Task.TaskID)
	if err != nil {
		return [2]string{}, err
	}
	if err := fixture.VerifyManifest(fx.Dir); err != nil {
		return [2]string{}, err
	}
	live := s.Live()
	diff, err := fx.BoundDiff(live)
	if err != nil {
		return [2]string{}, err
	}
	if err := ApplyDiff(ctx, s.Checkout.Dir, diff); err != nil {
		return [2]string{}, err
	}
	placed, err := fx.Bind(live)
	if err != nil {
		return [2]string{}, err
	}
	calls, err := fx.MCPCalls()
	if err != nil {
		return [2]string{}, err
	}
	if err := ReplayMCP(ctx, live, calls); err != nil {
		return [2]string{}, err
	}
	first, _, err := fx.Span()
	if err != nil {
		return [2]string{}, err
	}
	if err := sleepUntil(ctx, live.StartedAt.Add(first+time.Second)); err != nil {
		return [2]string{}, err
	}
	if r.Log != nil {
		r.Log("bound %s: %d transcript(s), %d MCP call(s), diff %d bytes, started_at %s", fx.Name(), len(placed), len(calls), len(diff), live.StartedAt.Format("15:04:05"))
	}
	return fx.Answers()
}

func (r *Replay) Graded(_ context.Context, s Solving, got Graded) error {
	fx, err := r.fixture(s.Task.TaskID)
	if err != nil {
		return err
	}
	if r.Log != nil {
		r.Log("graded %s: total %.2f scores %v tests %d/%d", fx.Name(), got.Expected.Total, got.Expected.Scores, got.Expected.Tests.Passed, got.Expected.Tests.Total)
	}
	if r.Rebaseline != "" {
		return rebaseline(fx, r.Rebaseline, got)
	}
	want, err := fx.Expected()
	if err != nil {
		return err
	}
	if r.TestsOnly {
		if want.Tests != got.Expected.Tests {
			return fmt.Errorf("%s: tests %d/%d, want %d/%d", fx.Name(), got.Expected.Tests.Passed, got.Expected.Tests.Total, want.Tests.Passed, want.Tests.Total)
		}
		return nil
	}
	tolerance := r.Tolerance
	if tolerance == 0 {
		tolerance = DefaultTolerance
	}
	if err := CompareExpected(want, got.Expected, tolerance); err != nil {
		return fmt.Errorf("%s: %w", fx.Name(), err)
	}
	return nil
}

func rebaseline(fx *fixture.Fixture, judgeDir string, got Graded) error {
	if err := os.RemoveAll(fx.JudgeDir()); err != nil {
		return err
	}
	if err := copyDir(judgeDir, fx.JudgeDir()); err != nil {
		return err
	}
	if err := fixture.WriteExpected(fx.Dir, got.Expected); err != nil {
		return err
	}
	return fixture.WriteManifest(fx.Dir)
}

func sleepUntil(ctx context.Context, at time.Time) error {
	wait := time.Until(at)
	if wait <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}
