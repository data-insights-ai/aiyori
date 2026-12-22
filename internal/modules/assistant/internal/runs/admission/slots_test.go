// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package admission_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
)

// sharedSlots are another replica's view of the same Redis: one count per
// key for every Slots that uses them, or a failure while down.
type sharedSlots struct {
	mu    sync.Mutex
	held  map[string]int
	bound int
	down  bool
}

func (s *sharedSlots) TryAcquire(_ context.Context, key string) (func(), bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down {
		return nil, false, errors.New("redis: connection refused")
	}
	if s.held[key] >= s.bound {
		return nil, false, nil
	}
	s.held[key]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.held[key]--
	}, true, nil
}

// Two work replicas grant a person PerPerson calls together, not each;
// a refusal or a failure of the shared slots leaves this replica's free.
func TestSlotsHoldThePerPersonBoundAcrossReplicas(t *testing.T) {
	shared := &sharedSlots{held: map[string]int{}, bound: 1}
	first, second := admission.NewSlots(4, 1, shared), admission.NewSlots(4, 1, shared)
	person := uuid.NewV7()

	release, ok, err := first.TryAcquire(t.Context(), person)
	if !ok || err != nil {
		t.Fatalf("first call: %v, %v", ok, err)
	}
	if _, ok, err := second.TryAcquire(t.Context(), person); ok || err != nil {
		t.Fatalf("a second call on the other replica: %v, %v; want refused", ok, err)
	}
	release()
	again, ok, err := second.TryAcquire(t.Context(), person)
	if !ok || err != nil {
		t.Fatalf("after the release: %v, %v", ok, err)
	}
	again()

	shared.down = true
	if _, ok, err := first.TryAcquire(t.Context(), person); ok || err == nil {
		t.Fatalf("with Redis down: %v, %v; want the failure", ok, err)
	}
	shared.down = false
	local, ok, _ := first.TryAcquire(t.Context(), person)
	if !ok {
		t.Fatal("a failed or refused call kept this replica's slot")
	}
	local()
}

func TestSlotsOrBoundsAPersonInThisProcess(t *testing.T) {
	slots := admission.SlotsOr(nil, runs.Limits{PerPerson: 1})
	person := uuid.NewV7()
	release, ok, _ := slots.TryAcquire(t.Context(), person)
	if !ok {
		t.Fatal("no slot")
	}
	defer release()
	if _, ok, _ := slots.TryAcquire(t.Context(), person); ok {
		t.Error("a second call of one person")
	}
}
