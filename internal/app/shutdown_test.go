// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// checkUntilShutdown runs a role's background tasks until started holds
// and then stops them; it returns an error for each task that ended before
// the shutdown, with an error or, unless named in mayFinish, with nil
// (runUntilShutdown, in the integration tests). started is also told how many
// tasks ended so far.
func checkUntilShutdown(ctx context.Context, tasks map[string]func(context.Context) error, started func(context.Context, int) bool,
	wait time.Duration, mayFinish ...string,
) error {
	run, stop := context.WithCancel(ctx)
	defer stop()
	type ended struct {
		name  string
		err   error
		early bool
	}
	done := make(chan ended, len(tasks))
	for name, fn := range tasks {
		go func() {
			err := fn(run)
			done <- ended{name: name, err: err, early: run.Err() == nil}
		}()
	}
	var errs []error
	finished := 0
	check := func(e ended) {
		switch {
		case e.err != nil:
			errs = append(errs, fmt.Errorf("%s failed before the shutdown: %w", e.name, e.err))
		case !slices.Contains(mayFinish, e.name):
			errs = append(errs, fmt.Errorf("%s returned before the shutdown", e.name))
		}
	}
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(wait)
	for !started(ctx, finished) {
		select {
		case e := <-done:
			finished++
			check(e)
		case <-deadline:
			return errors.Join(append(errs, errors.New("the role's tasks did not start"))...)
		case <-tick.C:
		}
	}
	stop()
	for range len(tasks) - finished {
		if e := <-done; e.early {
			check(e)
		}
	}
	return errors.Join(errs...)
}

// A task that returns nil before the shutdown fails the check, unless it
// is one that may finish; a task that fails always does.
func TestTheShutdownCheckCatchesATaskThatEndsEarly(t *testing.T) {
	t.Parallel()
	runs := func(ctx context.Context) error { <-ctx.Done(); return nil }
	once := func(context.Context) error { return nil }
	failed := func(context.Context) error { return errors.New("broken") }
	type tasks = map[string]func(context.Context) error
	cases := map[string]struct {
		tasks tasks
		ends  int
		want  string
	}{
		"all run, the marker once": {tasks{"relay": runs, "marker": once}, 1, ""},
		"a runner returns nil":     {tasks{"relay": once, "marker": once}, 2, "relay returned"},
		"a runner fails":           {tasks{"relay": failed}, 1, "broken"},
		"the marker fails":         {tasks{"marker": failed}, 1, "broken"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			// Started once the tasks that end have ended.
			started := func(_ context.Context, ended int) bool { return ended == c.ends }
			err := checkUntilShutdown(t.Context(), c.tasks, started, time.Minute, "marker")
			if (c.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.want) {
				t.Errorf("err %v, want %q", err, c.want)
			}
		})
	}
}
