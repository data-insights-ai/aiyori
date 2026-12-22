// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package admission says which runs go: how many at once (Slots), and how
// one that goes is ended before its time, by the person who stops its
// answer (Stops) or by a stop of the work role (Interrupted).
package admission

import (
	"context"
	"math"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/concurrency"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// SharedSlots bound the holders of a key at once across every work
// replica (rho-kit's redislock.Slots on the work role's Redis).
type SharedSlots interface {
	TryAcquire(ctx context.Context, key string) (release func(), ok bool, err error)
}

// Slots bound the model calls at once that internal/app builds:
// AI_MAX_RUNS in this process, and AI_MAX_RUNS_PER_PERSON for one person
// or one observed channel, shared by the answers, the observers and the
// slash commands, in this process and, with shared slots, across all work
// replicas.
type Slots struct {
	local  *concurrency.KeyedSlots[uuid.UUID]
	shared SharedSlots
	// held, when set, holds every slot back while it says so: an admin
	// switched the runs off (HoldWhile).
	held func() bool
}

// NewSlots allows total calls at once in this process and perPerson per
// key, counted in shared too unless it is nil.
func NewSlots(total, perPerson int, shared SharedSlots) *Slots {
	return &Slots{local: concurrency.NewKeyedSlots[uuid.UUID](max(total, 1), max(perPerson, 1)), shared: shared}
}

// SlotsOr is slots, or for nil slots of their own: unbounded in all,
// PerPerson for one person in this process. A channel of empty elements
// takes no memory however large, so math.MaxInt costs nothing.
func SlotsOr(slots *Slots, limits runs.Limits) *Slots {
	if slots != nil {
		return slots
	}
	return NewSlots(math.MaxInt, limits.PerPerson, nil)
}

// TryAcquire takes a slot of key without waiting: ok is false, and
// nothing is held, when this process or the shared slots have none free,
// or while the slots are held back.
// err is the shared slots' failure, and nothing is held then either.
func (s *Slots) TryAcquire(ctx context.Context, key uuid.UUID) (release func(), ok bool, err error) {
	if s.held != nil && s.held() {
		return nil, false, nil
	}
	local, ok := s.local.TryAcquire(key)
	if !ok || s.shared == nil {
		return local, ok, nil
	}
	shared, ok, err := s.shared.TryAcquire(ctx, key.String())
	if err != nil || !ok {
		local()
		return nil, false, err
	}
	return func() { shared(); local() }, true, nil
}

// HoldWhile holds every slot back while held says so: an answer, an
// observer's reading or a command waits as for a busy slot (runs.ErrBusy) and
// tries again later, while what holds a slot already finishes. The work
// role holds them while an admin switched the assistants' runs off.
func (s *Slots) HoldWhile(held func() bool) { s.held = held }
