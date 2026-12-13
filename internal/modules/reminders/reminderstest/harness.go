// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminderstest

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

// Harness is the reminders service on the real chat service, both on
// in-memory stores and one fake clock.
type Harness struct {
	*moduletest.Chats
	Store   *Store
	Service *reminders.Service
}

// NewHarness builds the harness.
func NewHarness(t testing.TB, opts ...reminders.Option) *Harness {
	h := &Harness{Chats: moduletest.NewChats(t)}
	h.Store = NewStore(h.Clock)
	h.Service = reminders.NewService(h.Store, h.Chats.Chats, h.Accounts, append([]reminders.Option{reminders.WithClock(h.Clock)}, opts...)...)
	return h
}

// Run runs the round once and returns how many fell due.
func (h *Harness) Run() int {
	h.T.Helper()
	n, err := h.Service.RunDue(h.T.Context())
	if err != nil {
		h.T.Fatalf("run due: %v", err)
	}
	return n
}

// EventsOf is the committed events of one type.
func (h *Harness) EventsOf(t reminders.EventType) []reminders.Event {
	var out []reminders.Event
	for _, e := range h.Store.Events() {
		if e.Type == t {
			out = append(out, e)
		}
	}
	return out
}
