// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/deciding"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

// vault is a team in an end-to-end encrypted channel with a document of
// ada's.
type vault struct {
	team
	epochs *documentstest.Epochs
	id     uuid.UUID
}

func newVault(t *testing.T) vault {
	t.Helper()
	f := vault{team: newTeam(t)}
	f.epochs = f.Encrypted(f.channel)
	in := f.NewSealed(1)
	d, err := f.Service.CreateSealed(f.ada, f.channel, in)
	if err != nil {
		t.Fatal(err)
	}
	f.id = in.DocumentID
	if d.ID != in.DocumentID || d.MessageID != in.MessageID || d.Version != 1 || d.Sealed == nil || d.Sealed.Snapshot != 1 {
		t.Fatalf("created: %+v", d)
	}
	return f
}

// send sends an entry made on version as ada or ben.
func (f vault) send(kind documents.EntryKind, version int) (documents.Entry, error) {
	return f.Service.SendSealed(f.ben, f.id, documentstest.Sealed(f.id, kind, version, f.epochs.Current))
}

func (f vault) sent(kind documents.EntryKind, version int) documents.Entry {
	f.T.Helper()
	e, err := f.send(kind, version)
	if err != nil {
		f.T.Fatalf("%s on %d: %v", kind, version, err)
	}
	return e
}

func (f vault) sealing() documents.Sealing {
	f.T.Helper()
	d, err := f.Service.Get(f.ben, f.id)
	if err != nil || d.Sealed == nil {
		f.T.Fatalf("get: %+v %v", d.Document, err)
	}
	return *d.Sealed
}

// The document and its message are stored as ciphertext, both or neither,
// and once however often its device sends them.
func TestASealedDocumentIsCreatedWithItsMessage(t *testing.T) {
	f := newTeam(t)
	f.Encrypted(f.channel)
	in := f.NewSealed(1)
	for range 2 {
		if _, err := f.Service.CreateSealed(f.ada, f.channel, in); err != nil {
			t.Fatal(err)
		}
	}
	list, err := f.Service.List(f.ben, f.channel, uuid.UUID{}, 10)
	if err != nil || len(list.Items) != 1 || list.Items[0].Sealed == nil || list.Items[0].Title != "encrypted" {
		t.Errorf("listed: %+v %v", list.Items, err)
	}
	stale := f.NewSealed(7)
	if _, err := f.Service.CreateSealed(f.ada, f.channel, stale); !errors.Is(err, documents.ErrStaleEpoch) {
		t.Errorf("of an epoch the group left: %v", err)
	}
	if _, err := f.Stack.Service.Message(f.ada, stale.MessageID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("its message: %v", err)
	}
	taken := f.NewSealed(1)
	taken.DocumentID = in.DocumentID
	if _, err := f.Service.CreateSealed(f.ben, f.channel, taken); !errors.Is(err, documents.ErrConflict) {
		t.Errorf("under another's id: %v", err)
	}
	bound := f.NewSealed(1)
	bound.Snapshot = in.Snapshot
	if _, err := f.Service.CreateSealed(f.ada, f.channel, bound); !errors.Is(err, documents.ErrInvalidInput) {
		t.Errorf("with another document's snapshot: %v", err)
	}
	if _, err := f.Stack.Service.Message(f.ada, bound.MessageID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the message of a document refused: %v", err)
	}
	plain := f.Channel(f.ada, "open", chat.KindPrivate).ID
	if _, err := f.Service.CreateSealed(f.ada, plain, f.NewSealed(1)); !errors.Is(err, documents.ErrConflict) {
		t.Errorf("in a conversation the server reads: %v", err)
	}
}

// The server orders what it cannot read: an entry goes on the newest
// version alone, in the group's epoch, and once.
func TestTheServerOrdersSealedEntries(t *testing.T) {
	f := newVault(t)
	in := documentstest.Sealed(f.id, documents.EntryCommit, 1, 1)
	for range 2 {
		e, err := f.Service.SendSealed(f.ben, f.id, in)
		if err != nil || e.Version != 2 || e.By != f.benID || e.Sealed != in.Sealed {
			t.Fatalf("a commit, sent again after a lost answer: %+v %v", e, err)
		}
	}
	if _, err := f.Service.SendSealed(f.ada, f.id, in); !errors.Is(err, documents.ErrConflict) {
		t.Errorf("another member's under that ref: %v", err)
	}
	if _, err := f.send(documents.EntryCommit, 1); !errors.Is(err, documents.ErrBehind) {
		t.Errorf("on an older version: %v", err)
	}
	if _, err := f.send(documents.EntryCommit, 3); !errors.Is(err, documents.ErrBehind) {
		t.Errorf("on a version that is not there yet: %v", err)
	}
	f.epochs.Current = 2
	if _, err := f.Service.SendSealed(f.ben, f.id, documentstest.Sealed(f.id, documents.EntryCommit, 2, 1)); !errors.Is(err, documents.ErrStaleEpoch) {
		t.Errorf("in an epoch the group left: %v", err)
	}
	f.sent(documents.EntrySnapshot, 2)
	f.epochs.Generation = 1
	reset := documentstest.Sealed(f.id, documents.EntryCommit, 3, 2)
	if _, err := f.Service.SendSealed(f.ben, f.id, reset); !errors.Is(err, documents.ErrInvalidInput) {
		t.Errorf("of the group before a reset: %v", err)
	}
	if got := f.sealing(); got != (documents.Sealing{Snapshot: 3, Epoch: 2}) {
		t.Errorf("after a snapshot of the new epoch: %+v", got)
	}
	all, more, err := f.Service.Sealed(f.ada, f.id, 0, 10)
	if err != nil || more || len(all) != 3 || all[1].Kind != documents.EntryCommit || all[2].Kind != documents.EntrySnapshot {
		t.Errorf("listed: %+v %t %v", all, more, err)
	}
	versions, _, err := f.Service.Versions(f.ada, f.id, 0, 10)
	if err != nil || len(versions) != 2 || versions[0].Version != 3 || !slices.Equal(versions[0].Authors, []uuid.UUID{f.benID}) {
		t.Errorf("its versions are its snapshots: %+v %v", versions, err)
	}
}

// A contested snapshot takes no commit and no other snapshot of its epoch
// beside it; a settling ends it.
func TestAContestedDocumentWaitsForASettling(t *testing.T) {
	f := newVault(t)
	f.sent(documents.EntryCommit, 1)
	if _, err := f.send(documents.EntrySettling, 2); !errors.Is(err, documents.ErrBehind) {
		t.Errorf("a settling of nothing: %v", err)
	}
	if e := f.sent(documents.EntryObjection, 1); e.Version != 1 {
		t.Errorf("an objection: %+v", e)
	}
	if _, err := f.send(documents.EntryObjection, 1); !errors.Is(err, documents.ErrConflict) {
		t.Errorf("a member's second: %v", err)
	}
	for kind, want := range map[documents.EntryKind]error{documents.EntryCommit: documents.ErrUnsettled, documents.EntrySnapshot: documents.ErrUnsettled} {
		if _, err := f.send(kind, 2); !errors.Is(err, want) || !f.sealing().Contested {
			t.Errorf("a %s while contested: %v", kind, err)
		}
	}
	objections, more, err := f.Service.Objections(f.ada, f.id, 1, uuid.UUID{})
	if err != nil || more || len(objections) != 1 || objections[0].By != f.benID {
		t.Errorf("objections: %+v %t %v", objections, more, err)
	}
	f.epochs.Current = 2
	f.sent(documents.EntrySnapshot, 2)
	f.sent(documents.EntryObjection, 3)
	f.sent(documents.EntrySettling, 3)
	if _, err := f.Service.SendSealed(f.ada, f.id, documentstest.Sealed(f.id, documents.EntryObjection, 3, 2)); !errors.Is(err, documents.ErrBehind) {
		t.Errorf("an objection once settled: %v", err)
	}
	f.sent(documents.EntryCommit, 4)
	if got := f.sealing(); got.Contested || !got.Settled {
		t.Errorf("settled: %+v", got)
	}
	changes := []documents.Change{}
	for _, e := range f.Store.Events() {
		changes = append(changes, e.Change)
	}
	want := []documents.Change{
		documents.Created, documents.TextMoved, documents.Objected, documents.TextMoved, documents.Saved, documents.Objected,
		documents.TextMoved, documents.TextMoved,
	}
	if !slices.Equal(changes, want) {
		t.Errorf("events: %v", changes)
	}
}

func TestWhatASealedEntryIsRefusedFor(t *testing.T) {
	f := newVault(t)
	entry := func(change func(*documents.NewEntry)) documents.NewEntry {
		in := documentstest.Sealed(f.id, documents.EntryCommit, 1, 1)
		change(&in)
		return in
	}
	for name, c := range map[string]struct {
		in   documents.NewEntry
		want error
	}{
		"another kind":  {entry(func(e *documents.NewEntry) { e.Kind = "note" }), documents.ErrInvalidInput},
		"no ref":        {entry(func(e *documents.NewEntry) { e.Ref = uuid.UUID{} }), documents.ErrInvalidInput},
		"nothing":       {entry(func(e *documents.NewEntry) { e.Sealed = "" }), documents.ErrInvalidInput},
		"no ASCII":      {entry(func(e *documents.NewEntry) { e.Sealed = "ä\x00" }), documents.ErrInvalidInput},
		"too much":      {entry(func(e *documents.NewEntry) { e.Sealed = strings.Repeat("s", 384<<10+1) }), documents.ErrInvalidInput},
		"no envelope":   {entry(func(e *documents.NewEntry) { e.Sealed = "AAAA" }), documents.ErrInvalidInput},
		"an old schema": {entry(func(e *documents.NewEntry) { e.Schema-- }), documents.ErrOutdated},
		"a new schema":  {entry(func(e *documents.NewEntry) { e.Schema++ }), documents.ErrNewer},
	} {
		if _, err := f.Service.SendSealed(f.ben, f.id, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	for name, claims := range map[string]func(e *documents.NewEntry, id *uuid.UUID, generation *int32){
		"kind":       func(e *documents.NewEntry, _ *uuid.UUID, _ *int32) { e.Kind = documents.EntrySnapshot },
		"version":    func(e *documents.NewEntry, _ *uuid.UUID, _ *int32) { e.Version++ },
		"ref":        func(e *documents.NewEntry, _ *uuid.UUID, _ *int32) { e.Ref = uuid.NewV7() },
		"schema":     func(e *documents.NewEntry, _ *uuid.UUID, _ *int32) { e.Schema++ },
		"epoch":      func(e *documents.NewEntry, _ *uuid.UUID, _ *int32) { e.Epoch = 5000 },
		"document":   func(_ *documents.NewEntry, id *uuid.UUID, _ *int32) { *id = uuid.NewV7() },
		"generation": func(_ *documents.NewEntry, _ *uuid.UUID, generation *int32) { *generation = 1 },
	} {
		in := entry(func(*documents.NewEntry) {})
		other, id, generation := in, f.id, int32(0)
		claims(&other, &id, &generation)
		in.Sealed = documentstest.Enveloped(id, other, generation).Sealed
		if _, err := f.Service.SendSealed(f.ben, f.id, in); !errors.Is(err, documents.ErrInvalidInput) {
			t.Errorf("an envelope of another %s: %v", name, err)
		}
	}
	twice := entry(func(e *documents.NewEntry) { e.Sealed = strings.Replace(e.Sealed, "{", `{"m":99,`, 1) })
	if _, err := f.Service.SendSealed(f.ben, f.id, twice); !errors.Is(err, documents.ErrInvalidInput) {
		t.Errorf("an envelope with two schemas: %v", err)
	}
	good := documentstest.Sealed(f.id, documents.EntryCommit, 1, 1)
	if _, err := f.Service.SendSealed(f.eve, f.id, good); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("someone outside: %v", err)
	}
	f.Agents[f.benID] = true
	if _, err := f.Service.SendSealed(f.ben, f.id, good); !errors.Is(err, documents.ErrForbidden) {
		t.Errorf("an agent: %v", err)
	}
	f.Agents[f.benID] = false
	f.Limiter.Left = 3
	good.Sealed += strings.Repeat(" ", 3*16<<10)
	if _, err := f.Service.SendSealed(f.ben, f.id, good); !errors.Is(err, documents.ErrTooMany) {
		t.Errorf("more than the minute's rate: %v", err)
	}
}

// What the server would have to read is refused on a sealed document.
func TestTheServerWritesInNoSealedDocument(t *testing.T) {
	f := newVault(t)
	_, sent := f.Service.Send(f.ada, f.id, documentstest.Typing(1, "x"))
	_, renamed := f.Service.Rename(f.ada, f.id, "Plan")
	_, restored := f.Service.Restore(f.ada, f.id, 1)
	edited := documents.NewEdit{DocumentID: f.id, Ref: uuid.NewV7(), Edits: []documents.BlockEdit{{Op: documents.OpAppend, Markdown: "x"}}}
	_, wrote := f.Service.Edit(f.ada, edited)
	_, undone := f.Service.Undo(f.ada, f.id, uuid.NewV7())
	_, _, created := f.Service.CreateDocument(f.ada, documents.NewDocument{ChannelID: f.channel, Title: "Plan", Markdown: "x"})
	_, opened := f.Service.OpenChannelDocumentIn(f.ada, f.channel, documents.Run{})
	_, set := f.Service.SetChannelDocument(f.ada, f.channel, f.id)
	_, section := f.Service.CheckSection(f.ada, f.channel, documents.SectionPurpose, "x")
	_, filled := f.Service.FillSection(f.ada, f.channel, documents.SectionPurpose, "x")
	for name, err := range map[string]error{
		"a template's document": f.Service.CheckDocument(f.ada, documents.NewDocument{ChannelID: f.channel, Title: "Plan"}),
		"a template's section":  section, "the section filled": filled,
		"made the channel's": set, "a channel document": opened, "a commit": sent, "a title": renamed,
		"a restore": restored, "an edit by blocks": wrote, "an undo": undone, "a document with a text": created,
	} {
		if !errors.Is(err, documents.ErrConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n, err := f.Service.SaveVersions(t.Context()); n != 0 || err != nil {
		t.Errorf("the round kept %d versions, %v", n, err)
	}
	if err := f.Service.Delete(f.ada, f.id); err != nil {
		t.Errorf("deleting one: %v", err)
	}
}

// No edit of automation is in a sealed document, not even one a store
// brought there: none is listed, waits, is accepted or rejected.
func TestASealedDocumentShowsNoEditsOfAutomation(t *testing.T) {
	f := newVault(t)
	e := documents.Edit{
		ID: uuid.NewV7(), DocumentID: f.id, ChannelID: f.channel, Suggested: true, Version: 1, At: f.Now, Text: jsontext.Value("[]"), Places: []documents.Range{},
	}
	if err := f.Store.InTx(t.Context(), func(ctx context.Context, tx documents.Store) error { return tx.InsertEdit(ctx, e) }); err != nil {
		t.Fatal(err)
	}
	if _, edits, err := f.Service.Edits(f.ada, f.id); len(edits) > 0 || err != nil {
		t.Errorf("listed: %+v %v", edits, err)
	}
	if waiting, err := f.Service.Waiting(f.ada, deciding.Key{}, 10); len(waiting) > 0 || err != nil {
		t.Errorf("waiting: %+v %v", waiting, err)
	}
	_, _, seen := f.Service.Suggestion(f.ada, e.ID)
	_, accepted := f.Service.Accept(f.ada, e.ID, "digest")
	rejected := f.Service.Reject(f.ada, e.ID)
	for name, err := range map[string]error{"seen": seen, "accepted": accepted, "rejected": rejected} {
		if !errors.Is(err, documents.ErrConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The server's search neither reads nor finds a sealed document, also not
// by the title the server keeps for it.
func TestTheServerSearchesNoSealedDocument(t *testing.T) {
	f := newVault(t)
	f.sent(documents.EntryCommit, 1)
	if n, err := f.Service.IndexTexts(t.Context()); n != 0 || err != nil {
		t.Errorf("the round read %d documents, %v", n, err)
	}
	hits, err := f.Service.FindTexts(f.ada, search.TextQuery{Words: []string{"encrypted"}, ChannelIDs: []uuid.UUID{f.channel}, Limit: 5})
	if len(hits) > 0 || err != nil {
		t.Errorf("found: %+v %v", hits, err)
	}
}

// Half the retention period after a snapshot the devices are asked for
// another, once the text changed.
func TestASnapshotComesDueAtHalfTheRetentionPeriod(t *testing.T) {
	f := newVault(t)
	f.sent(documents.EntryCommit, 1)
	period := 30 * 24 * time.Hour
	sweep := func(after time.Duration) documents.Sealing {
		t.Helper()
		now := f.Now.Add(after)
		if err := f.Service.MarkDue(t.Context(), now, []records.Expiry{{Before: now.Add(-period), Channel: f.channel}}); err != nil {
			t.Fatal(err)
		}
		return f.sealing()
	}
	if got := sweep(period/2 - time.Hour); got.Due {
		t.Error("due before half the period")
	}
	if got := sweep(period/2 + time.Hour); !got.Due {
		t.Error("not due after half the period")
	}
	events := f.Store.Events()
	if last := events[len(events)-1]; last.Change != documents.Due || last.DocumentID != f.id {
		t.Errorf("told: %+v", last)
	}
	f.sent(documents.EntrySnapshot, 2)
	if f.sealing().Due {
		t.Error("still due after a snapshot")
	}
}

// What was sealed goes with its conversation's period once a later snapshot
// covers it, not while a hold keeps the document, whose export has all of
// it, objections included, as ciphertext.
func TestAHoldKeepsWhatWasSealed(t *testing.T) {
	f := newVault(t)
	f.sent(documents.EntryCommit, 1)
	f.sent(documents.EntryObjection, 1)
	f.sent(documents.EntrySettling, 2)
	f.Now = f.Now.Add(day)
	f.sent(documents.EntrySnapshot, 3)
	f.sent(documents.EntryCommit, 4)
	hold := chat.Hold{Custodians: []uuid.UUID{f.benID}}
	f.Holds.Now = chat.Held{hold}
	expiry := records.Expiry{Channel: f.channel, Before: f.Now}
	if n := f.expire(expiry); n != (documents.Removed{}) {
		t.Errorf("removed under a hold: %+v", n)
	}
	lines, kinds := f.heldLines(hold)
	want := []string{"document", "snapshot", "objection", "commit", "settling", "snapshot", "commit"}
	slices.Sort(kinds[1:3])
	slices.Sort(want[1:3])
	if !slices.Equal(kinds, want) {
		t.Fatalf("exported %v, want %v", kinds, want)
	}
	if d := lines[0].Document; d.Sealed == nil || d.Markdown != "" || len(d.Tree) != 0 || lines[1].Sealed.Sealed == "" {
		t.Errorf("a text the server cannot read: %+v, or no ciphertext", d)
	}
	f.Holds.Now = nil
	if n := f.expire(expiry); n != (documents.Removed{Pruned: 1}) {
		t.Errorf("removed after the hold: %+v", n)
	}
	if _, kinds := f.heldLines(hold); !slices.Equal(kinds, []string{"document", "snapshot", "commit"}) {
		t.Errorf("left %v, want the newest snapshot and what follows", kinds)
	}
}
