package acceptance

import (
	"errors"
	"fmt"
	"runtime"
	"testing"
)

type testingT struct {
	testing.TB
	err error
}

func (t *testingT) Helper() {}

func (t *testingT) Error(args ...any) { t.fail(fmt.Sprint(args...), false) }

func (t *testingT) Errorf(format string, args ...any) { t.fail(fmt.Sprintf(format, args...), false) }

func (t *testingT) Fatal(args ...any) { t.fail(fmt.Sprint(args...), true) }

func (t *testingT) Fatalf(format string, args ...any) { t.fail(fmt.Sprintf(format, args...), true) }

func (t *testingT) FailNow() { t.fail("failed", true) }

func (t *testingT) fail(message string, stop bool) {
	t.err = errors.Join(t.err, errors.New(message))
	if stop {
		runtime.Goexit()
	}
}

func (w *world) withT(fn func(t *testingT)) error {
	t := &testingT{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(t)
	}()
	<-done
	return t.err
}
