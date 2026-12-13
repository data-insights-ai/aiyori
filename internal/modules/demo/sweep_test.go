// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package demo_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/demo"
)

// visits lists the ended visits it holds and erases them, failing once
// for the first when fail is set.
type visits struct {
	mu     sync.Mutex
	ended  []uuid.UUID
	fail   bool
	erased chan uuid.UUID
}

func (v *visits) EndedDemoVisitors(context.Context) ([]uuid.UUID, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.ended), nil
}

func (v *visits) EraseVisitor(_ context.Context, id uuid.UUID) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.fail {
		v.fail = false
		return errors.New("database down")
	}
	v.ended = slices.DeleteFunc(v.ended, func(e uuid.UUID) bool { return e == id })
	v.erased <- id
	return nil
}

func (v *visits) end(id uuid.UUID) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.ended = append(v.ended, id)
}

// An ended session wakes the sweep; an erasure that failed is tried again
// by the next round.
func TestTheSweepErasesEndedVisits(t *testing.T) {
	v := &visits{erased: make(chan uuid.UUID, 4), fail: true}
	sweep := demo.NewSweep(v, v, time.Millisecond, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- sweep.Run(ctx) }()
	first, second := uuid.New(), uuid.New()
	v.end(first)
	sweep.Wake() // the first try fails, the next round erases it
	if got := <-v.erased; got != first {
		t.Errorf("erased %v, want %v", got, first)
	}
	v.end(second)
	sweep.Wake()
	if got := <-v.erased; got != second {
		t.Errorf("erased %v, want %v", got, second)
	}
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
