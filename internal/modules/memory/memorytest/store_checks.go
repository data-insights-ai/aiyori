// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// errConstraint is the fake's answer to an entry the table refuses.
var errConstraint = errors.New("memorytest: an entry the table's constraints refuse")

// checked refuses an entry the table's constraints refuse: no decision is
// done, a proposal that does not count is neither done nor reminds, and
// only an action item is due.
func checked(e memory.Entry) error {
	done, reminds := !e.ClosedAt.IsZero(), e.ReminderID != uuid.UUID{}
	proposed := e.State == memory.StateProposed
	switch {
	case e.Kind == memory.KindDecision && done,
		proposed && (!e.ConfirmedAt.IsZero() || !e.Acting && (done || reminds)),
		e.Kind != memory.KindActionItem && (!e.DueAt.IsZero() || reminds),
		e.Kind == memory.KindDecision && e.OwnerID != uuid.UUID{}:
		return errConstraint
	}
	return nil
}
