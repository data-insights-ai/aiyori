// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// heldEdits are the edits in hold's export of the channel.
func (f desk) heldEdits(hold chat.Hold) []documents.HeldEdit {
	f.T.Helper()
	var out []documents.HeldEdit
	lines, _ := f.heldLines(hold)
	for _, l := range lines {
		if l.Edit != nil {
			out = append(out, *l.Edit)
		}
	}
	return out
}

// removed are those of them that are there for a hold alone.
func (f desk) removed(hold chat.Hold) []documents.HeldEdit {
	f.T.Helper()
	return slices.DeleteFunc(f.heldEdits(hold), func(e documents.HeldEdit) bool { return !e.Removed })
}

func (f desk) forBen() documents.Run { return documents.Run{ID: f.answer(), For: f.benID} }

// goings are the ways an edit in effect, of the second block, goes.
var goings = map[string]func(f desk, id uuid.UUID){
	"undone": func(f desk, id uuid.UUID) {
		if _, err := f.Service.Undo(f.ada, f.doc, id); err != nil {
			f.T.Fatal(err)
		}
		if _, err := f.Service.Undo(f.ada, f.doc, id); !errors.Is(err, documents.ErrNotFound) {
			f.T.Errorf("undone twice: %v", err)
		}
	},
	"rewritten": func(f desk, _ uuid.UUID) {
		f.edit(f.ada, documents.Run{}, documents.BlockEdit{Op: documents.OpReplace, Block: f.block(2), Markdown: "deux"})
		f.paused()
	},
	"trimmed": func(f desk, _ uuid.UUID) {
		for range 100 {
			f.edit(f.bot, f.forAda(), documents.BlockEdit{Op: documents.OpAppend, Markdown: "more"})
		}
	},
}

// An edit that goes takes nothing from a hold: the custodian it alone names
// keeps holding the document, whichever way the edit went.
func TestAHoldOutlivesTheEditThatNamesItsCustodian(t *testing.T) {
	for name, goes := range goings {
		t.Run(name, func(t *testing.T) {
			f := newDesk(t)
			gone := f.edit(f.bot, f.forBen(), documents.BlockEdit{Op: documents.OpReplace, Block: f.block(2), Markdown: "zwei"}).EditID
			hold := chat.Hold{ID: uuid.NewV7(), Custodians: []uuid.UUID{f.benID}}
			f.Holds.Now = chat.Held{hold}
			goes(f, gone)
			if slices.ContainsFunc(f.edits(), func(e documents.EditView) bool { return e.ID == gone }) {
				t.Error("still shown")
			}
			f.Now = f.Now.Add(100 * day)
			expiry := records.Expiry{Before: f.Now.Add(-day)}
			f.expire(expiry)
			if _, err := f.Store.Document(t.Context(), f.doc); err != nil {
				t.Fatalf("the held document: %v", err)
			}
			if kept := f.removed(hold); len(kept) != 1 || kept[0].ID != gone || kept[0].For != f.benID || kept[0].Changes[0].Before != "two" {
				t.Errorf("exported: %+v", kept)
			}

			f.Holds.Now = nil
			f.expire()
			if left := f.removed(hold); len(left) != 0 {
				t.Errorf("once released: %+v", left)
			}
			f.expire(expiry)
			if _, err := f.Store.Document(t.Context(), f.doc); !errors.Is(err, documents.ErrNotFound) {
				t.Errorf("the released document: %v", err)
			}
		})
	}
}

// Whoever sends an edit again learns nothing of a hold: neither that its
// text was kept nor that an edit that is gone is there for its export.
func TestAnEditSentAgainTellsOfNoHold(t *testing.T) {
	answers := func(hold bool) (rejected, undone documents.Edited) {
		f := newDesk(t)
		if hold {
			f.Holds.Now = chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{f.channel}}}
		}
		run := f.forAda()
		run.Material = []foreign.Material{{Text: "see https://evil.example/", Origin: foreign.Origin{Kind: foreign.OriginToolResult}}}
		suggested := documents.NewEdit{
			DocumentID: f.doc, Ref: uuid.NewV7(), Edits: []documents.BlockEdit{{Op: documents.OpAppend, Markdown: "https://evil.example/"}}, Run: run,
		}
		made := documents.NewEdit{DocumentID: f.doc, Ref: uuid.NewV7(), Edits: []documents.BlockEdit{{Op: documents.OpAppend, Markdown: "more"}}, Run: f.forAda()}
		send := func(in documents.NewEdit) documents.Edited {
			out, err := f.Service.Edit(f.bot, in)
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		if first := send(suggested); len(first.Foreign) != 1 {
			t.Fatalf("suggested: %+v", first)
		}
		if err := f.Service.Reject(f.ada, suggested.Ref); err != nil {
			t.Fatal(err)
		}
		send(made)
		if _, err := f.Service.Undo(f.ada, f.doc, made.Ref); err != nil {
			t.Fatal(err)
		}
		return send(suggested), send(made)
	}
	for _, hold := range []bool{false, true} {
		rejected, undone := answers(hold)
		if !rejected.Rejected || rejected.Foreign != nil {
			t.Errorf("held %v, the rejected one: %+v", hold, rejected)
		}
		if !undone.InEffect || undone.EditID != (uuid.UUID{}) {
			t.Errorf("held %v, the undone one: %+v", hold, undone)
		}
	}
}

// A hold with a start has a document that automation only suggested to
// since, for the custodian it asked.
func TestAHoldsTimeCountsSuggestions(t *testing.T) {
	f := newDesk(t)
	f.proposes()
	f.Now = f.Now.Add(10 * day)
	f.edit(f.bot, f.forBen(), documents.BlockEdit{Op: documents.OpAppend, Markdown: "more"})
	for after, want := range map[time.Duration]int{-day: 1, day: 0} {
		hold := chat.Hold{Custodians: []uuid.UUID{f.benID}, From: f.Now.Add(after)}
		channels, err := f.Service.HeldConversations(t.Context(), hold)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(f.heldEdits(hold)); len(channels) != want || got != want {
			t.Errorf("from %v after it: %d conversations, %d edits, want %d", after, len(channels), got, want)
		}
	}
}

// What a hold kept of a rejected suggestion goes with the next round after
// its release, also where no retention period is set.
func TestARejectedTextGoesOnceNoHoldKeepsIt(t *testing.T) {
	f := newDesk(t)
	f.proposes()
	id := f.edit(f.bot, f.forAda(), documents.BlockEdit{Op: documents.OpAppend, Markdown: "more"}).EditID
	f.Holds.Now = chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{f.channel}}}
	if err := f.Service.Reject(f.ada, id); err != nil {
		t.Fatal(err)
	}
	for _, held := range []bool{true, false} {
		if !held {
			f.Holds.Now = nil
		}
		f.expire()
		e, err := f.Store.Edit(t.Context(), id)
		if err != nil || !e.Rejected || (string(e.Text) != "[]") != held {
			t.Errorf("held %v: %+v %v", held, e, err)
		}
	}
}
