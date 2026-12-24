// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/internal/httpapi"
)

// covering answers what a hold covers.
type covering records.HeldScope

func (c covering) ScopeOf(context.Context, chat.Hold) (records.HeldScope, error) {
	return records.HeldScope(c), nil
}

// A hold's export has a restricted data set's rows, as they are and as
// they were, with whose rights wrote them.
func TestAHoldsExportHasTheRowsWhateverTheSetting(t *testing.T) {
	h := datasetstest.NewHarness(t)
	ada, adaID := h.Member()
	channel := h.Channel(ada, "figures", chat.KindPrivate).ID
	h.Scope = records.HeldScope{Channels: []uuid.UUID{channel}}
	in := datasetstest.Keyed()
	in.Settings = datasets.Settings{Audience: datasets.AudienceChosen, People: []uuid.UUID{adaID}}
	d := h.DataSet(ada, channel, in)
	h.Write(ada, d.ID, map[string]any{"queue": "a", "open": 1.0})
	h.Write(ada, d.ID, map[string]any{"queue": "a", "open": 2.0})
	held := httpapi.NewHeld(h.Service, covering(h.Scope))
	channels, err := held.HeldConversations(t.Context(), chat.Hold{})
	if err != nil || !slices.Equal(channels, []uuid.UUID{channel}) {
		t.Errorf("conversations %v %v", channels, err)
	}
	items, err := held.HeldItems(t.Context(), chat.Hold{From: h.Now, To: h.Now.Add(time.Second)}, channel)
	if err != nil || len(items) != 2 {
		t.Fatalf("items %+v %v", items, err)
	}
	for i, removed := range []time.Time{h.Now, {}} {
		r, ok := items[i].Value.(httpapi.HeldRow)
		if !ok || r.DataSet != d.Name || r.WrittenBy != adaID || r.Cells["open"] != float64(i+1) || !r.RemovedAt.Equal(removed) {
			t.Errorf("item %d: %+v", i, items[i])
		}
	}
}
