// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package admission

import (
	"context"
	"sync"
	"uuid"
)

// Stops are the work role's runs of answers that a stop ends at once: an
// answer's model call and a sandbox run of its script or browser, each
// by its answer, in the process that works the stop job. A run in another
// work replica stops at its next write, at most FlushEvery later, since
// the answer is closed (ADR 0021).
type Stops struct {
	mu   sync.Mutex
	runs map[uuid.UUID]map[*context.CancelFunc]struct{}
}

// NewStops returns an empty registry.
func NewStops() *Stops { return &Stops{runs: map[uuid.UUID]map[*context.CancelFunc]struct{}{}} }

// Watch returns a context of ctx that Stop of replyID cancels, and the
// function that ends the watch, which also cancels it. A nil Stops
// watches nothing.
func (s *Stops) Watch(ctx context.Context, replyID uuid.UUID) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	if s == nil {
		return ctx, cancel
	}
	key := &cancel
	s.mu.Lock()
	if s.runs[replyID] == nil {
		s.runs[replyID] = map[*context.CancelFunc]struct{}{}
	}
	s.runs[replyID][key] = struct{}{}
	s.mu.Unlock()
	return ctx, func() {
		s.mu.Lock()
		delete(s.runs[replyID], key)
		if len(s.runs[replyID]) == 0 {
			delete(s.runs, replyID)
		}
		s.mu.Unlock()
		cancel()
	}
}

// Stop cancels every run of replyID this process works and reports how
// many it canceled.
func (s *Stops) Stop(replyID uuid.UUID) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for cancel := range s.runs[replyID] {
		(*cancel)()
	}
	return len(s.runs[replyID])
}
