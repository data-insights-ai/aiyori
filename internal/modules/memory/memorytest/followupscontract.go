// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// followUps lists the open entries in effect that come due, for the event
// rules and the workflows' overdue entries.
func followUps(t *testing.T, s memory.Store) {
	ctx := t.Context()
	general := uuid.NewV7()
	from, to := day.Add(time.Hour), day.Add(2*time.Hour)
	due, late := actionItem(general, uuid.NewV7(), from), actionItem(general, uuid.NewV7(), to)
	early := actionItem(general, uuid.NewV7(), from.Add(-time.Microsecond))
	done, unowned, elsewhere := actionItem(general, uuid.NewV7(), from), actionItem(general, uuid.UUID{}, from), actionItem(uuid.NewV7(), uuid.NewV7(), from)
	done.ClosedAt, unowned.ReminderID = from, uuid.UUID{}
	proposed := newEntry(general, day)
	proposed.Kind, proposed.OwnerID, proposed.DueAt = memory.KindActionItem, uuid.NewV7(), from
	second := actionItem(general, uuid.NewV7(), to.Add(-time.Microsecond))
	question := confirmed(newEntry(general, day))
	question.Kind, question.OwnerID, question.ConfirmedAt = memory.KindQuestion, uuid.NewV7(), from
	// Automation's entries in effect count from their creation, reminded
	// and closed as confirmed ones are.
	acting, asked, actingDone := acted(actionItem(general, uuid.NewV7(), from)), acted(newEntry(general, day)), acted(actionItem(general, uuid.NewV7(), from))
	asked.Kind, asked.OwnerID, asked.CreatedAt = memory.KindQuestion, uuid.NewV7(), from
	actingDone.ClosedAt = from
	insert(t, s, second, question, due, early, late, done, unowned, elsewhere, proposed, acting, asked, actingDone)
	got, err := s.FollowUpsDue(ctx, general, memory.KindActionItem, from, to, uuid.UUID{}, 10)
	if err != nil || !slices.Equal(ids(got), sortedIDs(due, second, acting)) {
		t.Errorf("the action items due in the hour: %v, %v", ids(got), err)
	}
	if got, _ := s.FollowUpsDue(ctx, general, memory.KindActionItem, from, to, uuid.UUID{}, 1); !slices.Equal(ids(got), sortedIDs(due, second, acting)[:1]) {
		t.Errorf("the first due: %v", ids(got))
	}
	first := sortedIDs(due, second, acting)
	if got, _ := s.FollowUpsDue(ctx, general, memory.KindActionItem, from, to, first[0], 10); !slices.Equal(ids(got), first[1:]) {
		t.Errorf("the due after the first: %v", ids(got))
	}
	if got, _ := s.FollowUpsDue(ctx, general, memory.KindQuestion, from, to, uuid.UUID{}, 10); !slices.Equal(ids(got), sortedIDs(question, asked)) {
		t.Errorf("the questions confirmed or in effect in the hour: %v", ids(got))
	}
}

// acted is e as automation wrote it in effect: proposed, acting, never
// confirmed.
func acted(e memory.Entry) memory.Entry {
	e.State, e.ConfirmedBy, e.ConfirmedAt, e.Acting = memory.StateProposed, uuid.UUID{}, time.Time{}, true
	e.By = memory.By{Kind: memory.ByAssistant, RunID: uuid.NewV7()}
	return e
}
