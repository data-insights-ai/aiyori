// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package draftstest

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
)

// Harness is the drafts service on the real chat service, both on
// in-memory stores and one fake clock.
type Harness struct {
	*moduletest.Chats
	Store   *Store
	Service *drafts.Service
}

// NewHarness builds the harness.
func NewHarness(t testing.TB) *Harness {
	h := &Harness{Chats: moduletest.NewChats(t), Store: NewStore()}
	h.Service = drafts.NewService(h.Store, h.Parts, drafts.WithClock(h.Clock))
	return h
}

// EventsOf is the committed events of one type.
func (h *Harness) EventsOf(t drafts.EventType) []drafts.Event {
	var out []drafts.Event
	for _, e := range h.Store.Events() {
		if e.Type == t {
			out = append(out, e)
		}
	}
	return out
}
