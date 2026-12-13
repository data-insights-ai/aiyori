// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
)

// core is chat's service under a name of its own, so service can embed it
// beside presence's.
type core = chat.Service

// harness is chat's stack with presence on its fakes; service is the
// core and the part as one.
type harness struct {
	*chattest.Stack
	part    *presence.Service
	states  *states
	service struct {
		*core
		*presence.Service
	}
}

// states records the batches the service broadcasts and the watch lists
// it hands on; fail makes the next broadcast fail.
type states struct {
	batches [][]presence.State
	watches []presence.Watch
	fail    error
}

func (s *states) Broadcast(_ context.Context, b []presence.State) error {
	if err := s.fail; err != nil {
		s.fail = nil
		return err
	}
	s.batches = append(s.batches, b)
	return nil
}

func (s *states) Watch(_ context.Context, w presence.Watch) error {
	s.watches = append(s.watches, w)
	return nil
}

// away is a presence.DoNotDisturb with a set of people who have it on.
type away map[uuid.UUID]bool

func (a away) DoNotDisturb(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		if a[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

func newHarness(t *testing.T, opts ...presence.Option) *harness {
	h := &harness{Stack: chattest.NewStack(t), states: &states{}}
	opts = append([]presence.Option{presence.WithLive(h.Presence, h.Live), presence.WithStates(h.states, h.states)}, opts...)
	h.part = presence.New(h.Service, h.Store, opts...)
	h.Service.SetPresence(h.part)
	h.service.core, h.service.Service = h.Service, h.part
	return h
}
