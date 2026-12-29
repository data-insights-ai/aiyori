// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bds421/rho-kit/infra/v2/outbox"
)

// fetches is an outbox without entries that says when it was asked for them.
type fetches struct {
	outbox.RelayStore
	asked chan struct{}
}

func (f *fetches) FetchPending(context.Context, int) ([]outbox.Entry, error) {
	select {
	case f.asked <- struct{}{}:
	default:
	}
	return nil, nil
}
func (*fetches) CountPending(context.Context) (int64, error) { return 0, nil }
func (*fetches) ResetStaleProcessing(context.Context, time.Duration) (int64, error) {
	return 0, nil
}
func (*fetches) DeletePublishedBefore(context.Context, time.Time) (int64, error) { return 0, nil }
func (*fetches) DeleteFailedBefore(context.Context, time.Time) (int64, error)    { return 0, nil }

type nowhere struct{}

func (nowhere) Publish(context.Context, outbox.Entry) error { return nil }

// What the relay sends before the node runs reaches nobody and counts as
// sent, so the relay asks for nothing until then; a stop before it ends it.
func TestTheRelayWaitsForTheNode(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	store := &fetches{asked: make(chan struct{}, 1)}
	synctest.Test(t, func(t *testing.T) {
		tasks := tasksOf(rt, store)
		ctx, stop := context.WithTimeout(t.Context(), time.Minute) // the bubble's clock
		defer stop()
		if err := tasks["outbox-relay"](ctx); err != nil {
			t.Error(err)
		}
	})
	if len(store.asked) != 0 {
		t.Error("the relay asked for entries before the node ran")
	}
}

func TestTheRelayRunsOnceTheNodeDoes(t *testing.T) {
	t.Parallel()
	store := &fetches{asked: make(chan struct{}, 1)}
	tasks := tasksOf(testRealtime(t), store)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 2)
	for _, name := range []string{"outbox-relay", "realtime-node"} {
		go func() { ended <- tasks[name](ctx) }()
	}
	<-store.asked
	stop()
	for range 2 {
		if err := <-ended; err != nil {
			t.Error(err)
		}
	}
}

// tasksOf are what Run starts, by name, with a relay of store.
func tasksOf(rt *Server, store outbox.RelayStore) map[string]func(context.Context) error {
	tasks := map[string]func(context.Context) error{}
	rt.Run(func(name string, run func(context.Context) error) { tasks[name] = run },
		outbox.NewRelay(store, nowhere{}, slog.New(slog.DiscardHandler)))
	return tasks
}
