// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// statisticsCases are what a statistics.Store sums up of the workspace.
var statisticsCases = cases{
	{"each period counts public messages, their authors and the bytes still stored", weeklyActivity},
}

func weeklyActivity(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	public, private := channel(t, s, chat.KindPublic, "general", ada, 1), channel(t, s, chat.KindPrivate, "team", ada, 1)
	post(t, s, public.ID, ada, uuid.UUID{}, 2)
	post(t, s, public.ID, bob, uuid.UUID{}, 3)
	post(t, s, public.ID, ada, uuid.UUID{}, 4)
	post(t, s, private.ID, bob, uuid.UUID{}, 5)
	post(t, s, public.ID, bob, uuid.UUID{}, 12)
	upload(t, s, public.ID, ada, "a", "text/plain", 100, 3)
	gone := upload(t, s, public.ID, ada, "b", "text/plain", 50, 4)
	upload(t, s, private.ID, ada, "c", "text/plain", 7, 13)
	if err := s.MarkAttachmentDeleted(ctx, gone.ID, at(20)); err != nil {
		t.Fatal(err)
	}
	got := must(s.WeeklyActivity(ctx, []time.Time{at(0), at(10)}, []time.Time{at(10), at(20)}))(t)
	if len(got) != 2 || got[0].Messages != 3 || !sameSet(got[0].Authors, []uuid.UUID{ada, bob}) || got[0].UploadedBytes != 100 {
		t.Errorf("the first period: %+v", got)
	}
	if got[1].Messages != 1 || !sameSet(got[1].Authors, []uuid.UUID{bob}) || got[1].UploadedBytes != 0 {
		t.Errorf("the second period: %+v", got[1])
	}
	if n := must(s.StoredBytes(ctx))(t); n != 107 {
		t.Errorf("stored bytes: %d", n)
	}
}
