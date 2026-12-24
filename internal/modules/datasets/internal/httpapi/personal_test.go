// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"encoding/json/v2"
	"iter"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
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
	var items []module.HeldItem
	hold := chat.Hold{From: h.Now, To: h.Now.Add(time.Second)}
	// One at a time, as an export that goes on after a break.
	for after := ""; ; after = items[len(items)-1].Cursor {
		had := len(items)
		for item, err := range held.HeldItems(t.Context(), hold, channel, after) {
			if err != nil {
				t.Fatal(err)
			}
			items = append(items, item)
			break
		}
		if len(items) == had {
			break
		}
	}
	if len(items) != 2 {
		t.Fatalf("items %+v", items)
	}
	for _, err := range held.HeldItems(t.Context(), hold, channel, "nonsense") {
		if err == nil {
			t.Error("a cursor that is none")
		}
	}
	for i, removed := range []time.Time{h.Now, {}} {
		r, ok := items[i].Value.(httpapi.HeldRow)
		if !ok || r.DataSet != d.Name || r.WrittenBy != adaID || r.Cells["open"] != float64(i+1) || !r.RemovedAt.Equal(removed) {
			t.Errorf("item %d: %+v", i, items[i])
		}
	}
}

// lastRow gives a data set a row with an id behind every other.
func lastRow(t *testing.T, h *datasetstest.Harness, dataSet, by uuid.UUID) uuid.UUID {
	t.Helper()
	r := datasets.Row{
		ID: uuid.MustParse("ffffffff-ffff-7fff-bfff-ffffffffffff"), DataSetID: dataSet, Cells: datasets.Cells{"open": 3.0}, By: by, WrittenAt: h.Now,
	}
	err := h.Store.InTx(t.Context(), func(ctx context.Context, tx datasets.Store) error { return tx.InsertRows(ctx, []datasets.Row{r}) })
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

// A write that waits is one line with all its rows; one whose wait ends
// while the export is on it is there as the copies the hold kept, before
// the rows behind them.
func TestAHoldsExportHasTheWritesThatWait(t *testing.T) {
	h := datasetstest.NewHarness(t)
	ada, adaID := h.Member()
	channel := h.Channel(ada, "figures", chat.KindPrivate).ID
	h.Scope = records.HeldScope{Channels: []uuid.UUID{channel}}
	d := h.DataSet(ada, channel, datasetstest.Tickets(datasets.Settings{}))
	wait := func(open float64) uuid.UUID {
		flow := uuid.NewV7()
		h.Owners[flow] = adaID
		if err := h.Service.Connect(ada, flow, []uuid.UUID{d.ID}); err != nil {
			t.Fatal(err)
		}
		in := datasets.Fill{
			DataSetID: d.ID, WorkflowID: flow, EffectID: uuid.NewV7(), Propose: true, Rows: []map[string]any{{"open": open}, {"open": open}},
		}
		if out, err := h.Service.Fill(ada, in); err != nil || !out.Waits {
			t.Fatalf("filled %+v %v", out, err)
		}
		return in.EffectID
	}
	first, second := wait(1), wait(2)
	// On the page read before the wait ends, and behind the copies: a row
	// of another data set.
	other := h.DataSet(ada, channel, datasetstest.Tickets(datasets.Settings{}))
	last := lastRow(t, h, other.ID, adaID)
	var got []httpapi.HeldRow
	for item, err := range httpapi.NewHeld(h.Service, covering(h.Scope)).HeldItems(t.Context(), chat.Hold{}, channel, "") {
		r, ok := item.Value.(httpapi.HeldRow)
		if err != nil || !ok {
			t.Fatalf("item %+v %v", item, err)
		}
		if got = append(got, r); len(got) == 1 {
			if err := h.Service.Withdraw(t.Context(), second); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(got) != 4 || got[3].ID != last || got[0].ID != first || len(got[0].Waiting) != 2 || got[0].Cells != nil || got[0].WrittenBy != adaID {
		t.Fatalf("exported %+v", got)
	}
	for _, r := range got[1:3] {
		if r.Cells["open"] != 2.0 || r.RemovedAt.IsZero() || r.Waiting != nil {
			t.Errorf("the copy %+v", r)
		}
	}
}

// export are the lists of a person's export by name.
type export map[string][]any

// Items implements module.ExportWriter.
func (e export) Items(name string, items iter.Seq2[any, error]) {
	for item, err := range items {
		if err == nil {
			e[name] = append(e[name], item)
		}
	}
}

// Who left the readers of a data set they created has in their export
// that they created it, not what became of it.
func TestAnExportShowsAsMuchAsThePersonMaySee(t *testing.T) {
	h := datasetstest.NewHarness(t)
	ada, adaID := h.Member()
	ben, benID := h.Member()
	channel := h.Channel(ada, "figures", chat.KindPrivate).ID
	h.Joined(ada, channel, benID)
	d := h.DataSet(ben, channel, datasetstest.Keyed())
	exported := func() string {
		t.Helper()
		write, err := httpapi.Personal(h.Service, nil).Export(t.Context(), benID)
		if err != nil {
			t.Fatal(err)
		}
		out := export{}
		write(out)
		b, err := json.Marshal(out["dataSets"])
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := exported(); !strings.Contains(got, d.Name) || strings.Contains(got, "rowCount") || strings.Contains(got, "workflows") {
		t.Errorf("as a reader: %s", got)
	}
	hidden := func(name string) {
		t.Helper()
		got := exported()
		if strings.Contains(got, d.Name) || strings.Contains(got, "queue") || !strings.Contains(got, d.ID.String()) || !strings.Contains(got, "createdAt") {
			t.Errorf("%s: %s", name, got)
		}
	}
	readers := func(audience datasets.Audience, version int, people ...uuid.UUID) {
		t.Helper()
		if _, err := h.Service.Update(ada, d.ID, datasets.Change{Version: version, Audience: &audience, Readers: true, People: people}); err != nil {
			t.Fatal(err)
		}
	}
	readers(datasets.AudienceChosen, 1, adaID)
	hidden("not among the chosen")
	readers(datasets.AudienceChannel, 2)
	if err := h.Channels.RemoveMember(ada, channel, benID); err != nil {
		t.Fatal(err)
	}
	hidden("once outside the channel")
}
