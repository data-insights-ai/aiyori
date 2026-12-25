// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

var at = time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)

func state(text string) documents.State {
	return documents.State{Schema: 1, Tree: jsontext.Value(`{"type":"doc","text":"` + text + `"}`)}
}

func document(channelID, by uuid.UUID) documents.Document {
	return documents.Document{
		ID: uuid.NewV7(), ChannelID: channelID, MessageID: uuid.NewV7(), Title: "Plan", CreatedBy: by, UpdatedBy: by, CreatedAt: at, UpdatedAt: at,
	}
}

func insert(ctx context.Context, t *testing.T, s documents.Store, d documents.Document, limit int) error {
	t.Helper()
	return s.InTx(ctx, func(ctx context.Context, tx documents.Store) error { return tx.Insert(ctx, d, state("empty"), limit) })
}

func appended(ctx context.Context, t *testing.T, s documents.Store, id, by, ref uuid.UUID, version int) (documents.Commit, bool) {
	t.Helper()
	c := documents.Commit{DocumentID: id, Version: version, Ref: ref, Steps: jsontext.Value(`[{"stepType":"replace"}]`), By: by, At: at}
	var stored bool
	err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
		var err error
		stored, err = tx.Append(ctx, c, state("changed"))
		return err
	})
	if err != nil {
		t.Fatalf("append %d: %v", version, err)
	}
	return c, stored
}

func ids(list []documents.Document) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, d := range list {
		out[i] = d.ID
	}
	return out
}

// forget makes documents name person no more.
func forget(ctx context.Context, t *testing.T, s documents.Store, person uuid.UUID, ids ...uuid.UUID) {
	t.Helper()
	for _, id := range ids {
		err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
			return tx.ForgetPeople(ctx, id, []uuid.UUID{person})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// StoreContract is what every documents.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) documents.Store) {
	for name, holds := range map[string]func(*testing.T, documents.Store){
		"a conversation's documents":      holdsDocuments,
		"a failed change leaves nothing":  holdsRollback,
		"commits in order":                holdsCommits,
		"a channel's one document":        holdsChannelDocument,
		"a document's other message":      holdsAnotherMessage,
		"a replaced channel document":     holdsReplacedRetention,
		"versions":                        holdsVersions,
		"where commits came from":         holdsCauses,
		"comments":                        holdsComments,
		"edits":                           holdsEdits,
		"edits that go":                   letsEditsGo,
		"rejected suggestions":            keepsRejections,
		"edits that are swept":            sweepsEdits,
		"edits a legal hold keeps":        keepsHeldEdits,
		"a rejected one's text":           clearsRejectedText,
		"edits in a hold's time":          datesEdits,
		"suggestions that wait":           listsSuggestions,
		"the index of the search":         holdsIndex,
		"an index behind its document":    holdsBehind,
		"the rank behind a document":      holdsRankBehind,
		"an index that cannot be written": holdsFailures,
		"the search's rank and phrases":   holdsRank,
		"the policy by its version":       holdsPolicy,
		"a person's data and its erasure": holdsPersonal,
		"sealed entries in order":         holdsSealed,
		"no index of a sealed document":   holdsSealedUnsearched,
		"a snapshot and its objections":   holdsObjections,
		"a snapshot that comes due":       holdsDue,
		"what retention finds and prunes": holdsRetention,
		"whom the documents name":         holdsNaming,
	} {
		t.Run(name, func(t *testing.T) { holds(t, open(t)) })
	}
}

func holdsDocuments(t *testing.T, s documents.Store) {
	ctx, channel, by := t.Context(), uuid.NewV7(), uuid.NewV7()
	first, second, other := document(channel, by), document(channel, by), document(uuid.NewV7(), by)
	for _, d := range []documents.Document{first, second, other} {
		if err := insert(ctx, t, s, d, 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := insert(ctx, t, s, document(channel, by), 2); !errors.Is(err, documents.ErrConflict) {
		t.Errorf("one more than the limit: %v", err)
	}
	got, st, err := s.State(ctx, first.ID)
	if err != nil || got.MessageID != first.MessageID || got.Title != "Plan" || got.CreatedBy != by || !got.CreatedAt.Equal(at) ||
		st.Schema != 1 || len(st.Tree) == 0 {
		t.Errorf("state: %+v %+v %v", got, st, err)
	}
	page, err := s.Of(ctx, channel, uuid.UUID{}, 1)
	if err != nil || !slices.Equal(ids(page), []uuid.UUID{second.ID}) {
		t.Errorf("first page: %v %v", ids(page), err)
	}
	page, err = s.Of(ctx, channel, second.ID, 5)
	if err != nil || !slices.Equal(ids(page), []uuid.UUID{first.ID}) {
		t.Errorf("second page: %v %v", ids(page), err)
	}
	later := at.Add(time.Hour)
	renamed, err := s.Rename(ctx, first.ID, "Budget", other.ID, later)
	if err != nil || renamed.Title != "Budget" || renamed.UpdatedBy != other.ID || !renamed.UpdatedAt.Equal(later) || renamed.Version != 0 {
		t.Errorf("renamed: %+v %v", renamed, err)
	}
	remove := func(id uuid.UUID) error {
		return s.InTx(ctx, func(ctx context.Context, tx documents.Store) error { return tx.Delete(ctx, id) })
	}
	if err := remove(first.ID); err != nil {
		t.Fatal(err)
	}
	for what, err := range map[string]error{
		"delete again": remove(first.ID),
		"read":         func() error { _, err := s.Document(ctx, first.ID); return err }(),
		"rename":       func() error { _, err := s.Rename(ctx, first.ID, "x", by, at); return err }(),
	} {
		if !errors.Is(err, documents.ErrNotFound) {
			t.Errorf("%s of a deleted document: %v", what, err)
		}
	}
	for message, want := range map[uuid.UUID]bool{first.MessageID: false, second.MessageID: true} {
		has, err := s.ByMessage(ctx, message)
		if err != nil || has != want {
			t.Errorf("message %s: %v %v, want %v", message, has, err, want)
		}
	}
}

func holdsRollback(t *testing.T, s documents.Store) {
	ctx, d, failed := t.Context(), document(uuid.NewV7(), uuid.NewV7()), errors.New("failed")
	err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
		if err := tx.Insert(ctx, d, state("empty"), 5); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("the change: %v", err)
	}
	if _, err := s.Document(ctx, d.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("after it failed: %v", err)
	}
	if err := s.Emit(ctx, documents.Event{ChannelID: d.ChannelID, DocumentID: d.ID}); err == nil {
		t.Error("an event outside a transaction")
	}
}

func holdsChannelDocument(t *testing.T, s documents.Store) {
	ctx, channel := t.Context(), uuid.NewV7()
	first, second, other := document(channel, uuid.NewV7()), document(channel, uuid.NewV7()), document(uuid.NewV7(), uuid.NewV7())
	for _, d := range []documents.Document{first, second, other} {
		if err := insert(ctx, t, s, d, 5); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.ChannelDocument(ctx, channel)
	if !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("before one is set: %v", err)
	}
	set := func(id uuid.UUID) error {
		return s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
			d, err := tx.SetChannelDocument(ctx, channel, id, at)
			if err == nil && (d.ID != id || !d.ChannelDocument) {
				t.Errorf("set: %+v", d)
			}
			return err
		})
	}
	for _, id := range []uuid.UUID{first.ID, second.ID, second.ID} {
		if err := set(id); err != nil {
			t.Fatal(err)
		}
		got, err := s.ChannelDocument(ctx, channel)
		if err != nil || got.ID != id || !got.ChannelDocument {
			t.Errorf("the channel's: %+v %v, want %s", got, err, id)
		}
	}
	before, err := s.Document(ctx, first.ID)
	if err != nil || before.ChannelDocument {
		t.Errorf("the one before: %+v %v", before, err)
	}
	if err := set(other.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("another channel's document: %v", err)
	}
}

// A document found by its message is found by the new one alone.
func holdsAnotherMessage(t *testing.T, s documents.Store) {
	ctx, message, d := t.Context(), uuid.NewV7(), document(uuid.NewV7(), uuid.NewV7())
	if err := insert(ctx, t, s, d, 5); err != nil {
		t.Fatal(err)
	}
	err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
		got, err := tx.SetMessage(ctx, d.ID, message)
		if err == nil && (got.ID != d.ID || got.MessageID != message) {
			t.Errorf("set: %+v", got)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uuid.UUID]bool{message: true, d.MessageID: false} {
		found, err := s.ByMessage(ctx, id)
		if err != nil || found != want {
			t.Errorf("by message %s: %v %v, want %v", id, found, err, want)
		}
	}
}

func holdsCommits(t *testing.T, s documents.Store) {
	ctx, by, d := t.Context(), uuid.NewV7(), document(uuid.NewV7(), uuid.NewV7())
	if err := insert(ctx, t, s, d, 5); err != nil {
		t.Fatal(err)
	}
	var sent []documents.Commit
	for v := 1; v <= 3; v++ {
		c, stored := appended(ctx, t, s, d.ID, by, uuid.NewV7(), v)
		if !stored {
			t.Fatalf("commit %d refused", v)
		}
		sent = append(sent, c)
	}
	if _, again := appended(ctx, t, s, d.ID, by, sent[2].Ref, 4); again {
		t.Error("the same commit stored twice")
	}
	late, stored := appended(ctx, t, s, d.ID, by, uuid.NewV7(), 3)
	if stored {
		t.Error("a second commit of version 3 stored")
	}
	if _, err := s.CommitByRef(ctx, d.ID, late.Ref); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("the refused commit by its ref: %v", err)
	}
	got, err := s.CommitByRef(ctx, d.ID, sent[1].Ref)
	if err != nil || got.Version != 2 || got.By != by || !got.At.Equal(at) || len(got.Steps) == 0 {
		t.Errorf("by ref: %+v %v", got, err)
	}
	for _, c := range []struct{ after, limit, bytes, first, n int }{
		{0, 2, 1 << 20, 1, 2}, {1, 5, 1 << 20, 2, 2}, {3, 5, 1 << 20, 0, 0}, {0, 5, 1, 1, 1}, {0, 5, len(sent[0].Steps) + 1, 1, 2},
	} {
		list, err := s.Commits(ctx, d.ID, c.after, c.limit, c.bytes)
		if err != nil || len(list) != c.n || c.n > 0 && list[0].Version != c.first {
			t.Errorf("%+v: %+v %v", c, list, err)
		}
	}
	now, st, err := s.State(ctx, d.ID)
	if err != nil || now.Version != 3 || now.UpdatedBy != by || string(st.Tree) == string(state("empty").Tree) {
		t.Errorf("the document: %+v %s %v", now, st.Tree, err)
	}
}

func holdsPolicy(t *testing.T, s documents.Store) {
	ctx, admin := t.Context(), uuid.NewV7()
	p, err := s.Policy(ctx)
	if err != nil || p != documents.DefaultPolicy() {
		t.Errorf("before one is set: %+v %v", p, err)
	}
	next := documents.Policy{
		Version: 1, Creators: documents.CreatorsManagers, UpdatedBy: admin, UpdatedAt: at,
		Limits: documents.Limits{PerConversation: 3, Blocks: 40, StateBytes: 5000, CommitBytes: 6000},
	}
	for v := range 2 {
		next.Version = v + 1
		if err := s.SetPolicy(ctx, next, v); err != nil {
			t.Fatalf("from %d: %v", v, err)
		}
		if err := s.SetPolicy(ctx, next, v); !errors.Is(err, documents.ErrStale) {
			t.Errorf("from %d again: %v", v, err)
		}
	}
	p, err = s.Policy(ctx)
	if err != nil || p.Version != 2 || p.Creators != next.Creators || p.Limits != next.Limits || p.UpdatedBy != admin || !p.UpdatedAt.Equal(at) {
		t.Errorf("after: %+v %v", p, err)
	}
	if err := s.ForgetSetters(ctx, []uuid.UUID{admin}); err != nil {
		t.Fatal(err)
	}
	p, err = s.Policy(ctx)
	if err != nil || p.UpdatedBy != (uuid.UUID{}) || p.Version != 2 {
		t.Errorf("once the admin is erased: %+v %v", p, err)
	}
}

func holdsPersonal(t *testing.T, s documents.Store) {
	ctx, ada, ben := t.Context(), uuid.NewV7(), uuid.NewV7()
	mine, theirs := document(uuid.NewV7(), ada), document(uuid.NewV7(), ben)
	for _, d := range []documents.Document{mine, theirs} {
		if err := insert(ctx, t, s, d, 5); err != nil {
			t.Fatal(err)
		}
		appended(ctx, t, s, d.ID, ada, uuid.NewV7(), 1)
		appended(ctx, t, s, d.ID, ben, uuid.NewV7(), 2)
	}
	appended(ctx, t, s, theirs.ID, ada, uuid.NewV7(), 3)
	created, err := s.CreatedBy(ctx, ada)
	if err != nil || !slices.Equal(ids(created), []uuid.UUID{mine.ID}) {
		t.Errorf("created: %v %v", ids(created), err)
	}
	sent, err := s.CommitsBy(ctx, ada, documents.Commit{}, 5)
	if err != nil || len(sent) != 3 || sent[0].By != ada || sent[1].By != ada {
		t.Errorf("sent: %+v %v", sent, err)
	}
	// The next page starts in the next document, or later in the same one.
	for i, after := range sent[:2] {
		next, err := s.CommitsBy(ctx, ada, after, 1)
		if err != nil || len(next) != 1 || next[0].Ref != sent[i+1].Ref {
			t.Errorf("sent, page %d: %+v %v", i+2, next, err)
		}
	}
	forget(ctx, t, s, ada, mine.ID)
	created, err = s.CreatedBy(ctx, ada)
	if err != nil || len(created) != 0 {
		t.Errorf("created once erased: %v %v", ids(created), err)
	}
	left, err := s.Commits(ctx, mine.ID, 0, 5, 1<<20)
	if err != nil || len(left) != 2 || left[0].By != (uuid.UUID{}) || left[1].By != ben {
		t.Errorf("commits once erased: %+v %v", left, err)
	}
	d, err := s.Document(ctx, mine.ID)
	if err != nil || d.CreatedBy != (uuid.UUID{}) || d.UpdatedBy != ben {
		t.Errorf("the document once erased: %+v %v", d, err)
	}
}
