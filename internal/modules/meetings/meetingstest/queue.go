// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetingstest

import (
	"cmp"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// slot is what the leased queues keep of an import, a feed's or a call's.
type slot struct {
	ID        uuid.UUID
	Status    *meetings.ImportStatus
	Attempts  *int
	Error     *string
	MessageID *uuid.UUID
	Next      **time.Time
	UpdatedAt *time.Time
}

func importSlot(i *meetings.Import) slot {
	return slot{i.ID, &i.Status, &i.Attempts, &i.Error, &i.MessageID, &i.NextAttemptAt, &i.UpdatedAt}
}

func callImportSlot(i *meetings.CallImport) slot {
	return slot{i.ID, &i.Status, &i.Attempts, &i.Error, &i.MessageID, &i.NextAttemptAt, &i.UpdatedAt}
}

// claimDue takes the pending item due first at now, as the queries do:
// it counts an attempt, leases it until leaseUntil and fixes its message.
func claimDue[T any](items map[uuid.UUID]T, of func(*T) slot, now, leaseUntil time.Time, messageID uuid.UUID) (T, bool) {
	var due []T
	for _, i := range items {
		s := of(&i)
		if *s.Status == meetings.ImportPending && !(*s.Next).After(now) {
			due = append(due, i)
		}
	}
	if len(due) == 0 {
		var zero T
		return zero, false
	}
	i := slices.MinFunc(due, func(a, b T) int { return (*of(&a).Next).Compare(**of(&b).Next) })
	s := of(&i)
	*s.Attempts++
	*s.Next = &leaseUntil
	*s.MessageID = cmp.Or(*s.MessageID, messageID)
	items[s.ID] = i
	return i, true
}

// finish stores an attempt's outcome while its lease holds.
func finish[T any](items map[uuid.UUID]T, of func(*T) slot, out T, lease time.Time) error {
	o := of(&out)
	stored, ok := items[o.ID]
	s := of(&stored)
	switch {
	case !ok:
		return nil
	case *s.Status != meetings.ImportPending || !(*s.Next).Equal(lease):
		return batchworker.ErrLeaseLost
	}
	*s.Status, *s.Error, *s.Next, *s.UpdatedAt = *o.Status, *o.Error, *o.Next, *o.UpdatedAt
	items[o.ID] = stored
	return nil
}
