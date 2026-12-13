// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

type use struct {
	at       time.Time
	external int
}

// UseWithin implements runs.TrustUses: it counts the uses of the hour
// before at and records this one only within caps.
func (h *Hooks) UseWithin(_ context.Context, rule uuid.UUID, at time.Time, external int, caps runs.Caps) (bool, runs.Caps, error) {
	defer h.lock()()
	if h.UsesErr != nil {
		return false, runs.Caps{}, h.UsesErr
	}
	ok, used := h.within(rule, at, external, caps)
	if !ok {
		return false, used, nil
	}
	if h.uses == nil {
		h.uses = map[uuid.UUID][]use{}
	}
	h.uses[rule] = append(h.uses[rule], use{at: at, external: external})
	return true, used, nil
}

// Within implements runs.TrustUses.
func (h *Hooks) Within(_ context.Context, rule uuid.UUID, at time.Time, external int, caps runs.Caps) (bool, runs.Caps, error) {
	defer h.lock()()
	if h.UsesErr != nil {
		return false, runs.Caps{}, h.UsesErr
	}
	ok, used := h.within(rule, at, external, caps)
	return ok, used, nil
}

// within counts rule's uses of the hour before at and says one more with
// external outside recipients stays within caps.
func (h *Hooks) within(rule uuid.UUID, at time.Time, external int, caps runs.Caps) (bool, runs.Caps) {
	var used runs.Caps
	for _, u := range h.uses[rule] {
		if u.at.After(at.Add(-time.Hour)) {
			used.Calls, used.External = used.Calls+1, used.External+u.external
		}
	}
	return used.Calls < caps.Calls && used.External+external <= caps.External, used
}
