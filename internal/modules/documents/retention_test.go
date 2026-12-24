// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

const day = 24 * time.Hour

// replied is a document of ada's with a reply of ben's in its thread.
func (f team) replied(title string) (documents.Text, uuid.UUID) {
	f.T.Helper()
	d := f.Document(f.ada, f.channel, title)
	root, err := f.Stack.Service.Message(f.ben, d.MessageID)
	if err != nil {
		f.T.Fatal(err)
	}
	return d, f.Reply(f.ben, root, "agreed", false).ID
}

// there reports whether the document and the messages are.
func (f team) there(d documents.Text, messages ...uuid.UUID) (doc bool, left int) {
	f.T.Helper()
	_, err := f.Store.Document(f.T.Context(), d.ID)
	for _, id := range append(messages, d.MessageID) {
		if m, err := f.Stack.Store.MessageByID(f.T.Context(), id); err == nil && !m.Deleted() {
			left++
		}
	}
	return err == nil, left
}

func (f team) expire(e ...records.Expiry) documents.Removed {
	f.T.Helper()
	out, err := f.Service.Expire(f.T.Context(), f.Now, e)
	if err != nil {
		f.T.Fatal(err)
	}
	return out
}

func TestDeletingADocumentTakesItsThread(t *testing.T) {
	f := newTeam(t)
	d, reply := f.replied("Plan")
	f.Holds.Now = chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{f.benID}}}
	err := f.Service.Delete(f.ada, d.ID)
	if !errors.Is(err, documents.ErrKept) || !errors.Is(err, documents.ErrConflict) {
		t.Errorf("while a hold covers the reply: %v", err)
	}
	if doc, left := f.there(d, reply); !doc || left != 2 {
		t.Errorf("refused, yet the document is there %v with %d messages", doc, left)
	}
	f.Holds.Now = nil
	if err := f.Service.Delete(f.ada, d.ID); err != nil {
		t.Fatal(err)
	}
	if doc, left := f.there(d, reply); doc || left != 0 {
		t.Errorf("deleted, yet the document is there %v with %d messages", doc, left)
	}
	if err := f.Service.Delete(f.ada, d.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("again: %v", err)
	}
}

// What a hold covers a document by.
func TestAHoldKeepsADocument(t *testing.T) {
	for name, tc := range map[string]struct {
		hold func(f team) chat.Hold
		kept bool
	}{
		"its conversation": {func(f team) chat.Hold { return chat.Hold{Channels: []uuid.UUID{f.channel}} }, true},
		"its creator":      {func(f team) chat.Hold { return chat.Hold{Custodians: []uuid.UUID{f.adaID}} }, true},
		"who wrote in it":  {func(f team) chat.Hold { return chat.Hold{Custodians: []uuid.UUID{f.benID}} }, true},
		"someone else":     {func(f team) chat.Hold { return chat.Hold{Custodians: []uuid.UUID{f.eveID}} }, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTeam(t)
			d := f.Document(f.ada, f.channel, "Plan")
			f.Send(f.ben, d.ID, documentstest.Typing(0, "hello"))
			f.paused()
			f.Send(f.ada, d.ID, documentstest.Typing(1, "oh "))
			f.paused()
			f.Holds.Now = chat.Held{tc.hold(f)}
			f.Now = f.Now.Add(100 * day)
			f.expire(records.Expiry{Before: f.Now.Add(-day)})
			if doc, _ := f.there(d); doc != tc.kept {
				t.Fatalf("there: %v, want %v", doc, tc.kept)
			}
			if !tc.kept {
				return
			}
			versions, _, err := f.Service.Versions(f.ada, d.ID, 0, 10)
			commits, commitsErr := f.Store.Commits(t.Context(), d.ID, 0, 10, 1<<20)
			if err != nil || commitsErr != nil || len(versions) != 2 || len(commits) != 2 {
				t.Errorf("a held one lost %d of 2 versions, %d of 2 commits: %v %v", 2-len(versions), 2-len(commits), err, commitsErr)
			}
		})
	}
}

// A document nobody changed for the period goes with its thread; chat's
// own sweep leaves the thread of one that lives, however old.
func TestADocumentExpiresWithItsThread(t *testing.T) {
	f := newTeam(t)
	old, reply := f.replied("Old")
	edited, comment := f.replied("Edited")
	plain := f.Post(f.ada, f.channel, "a message")
	f.Now = f.Now.Add(30 * day)
	f.Send(f.ada, edited.ID, documentstest.Typing(0, "hello"))
	e := records.Expiry{Before: f.Now.Add(-day), Channel: f.channel}
	if _, err := f.Records.ExpireMessages(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Stack.Store.MessageByID(t.Context(), plain.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("chat's sweep left a plain message: %v", err)
	}
	if doc, left := f.there(old, reply); !doc || left != 2 {
		t.Errorf("after chat's sweep the old one is there %v with %d messages", doc, left)
	}
	if got := f.expire(e); got.Documents != 1 {
		t.Errorf("removed %+v, want one document", got)
	}
	if doc, left := f.there(old, reply); doc || left != 0 {
		t.Errorf("the old one is there %v with %d messages", doc, left)
	}
	if doc, left := f.there(edited, comment); !doc || left != 2 {
		t.Errorf("the edited one is there %v with %d messages", doc, left)
	}
	if e := f.Store.Events(); e[len(e)-1] != (documents.Event{ChannelID: f.channel, DocumentID: old.ID, Change: documents.Deleted}) {
		t.Errorf("events: %+v", e)
	}
}

// A channel's document keeps its text, message and thread, and loses its
// history; one that was replaced follows the period from then on.
func TestAChannelsDocumentStaysWhileItsHistoryExpires(t *testing.T) {
	f := newTeam(t)
	d, reply := f.replied("Handbook")
	if _, err := f.Service.SetChannelDocument(f.ada, f.channel, d.ID); err != nil {
		t.Fatal(err)
	}
	f.Send(f.ada, d.ID, documentstest.Typing(0, "one"))
	f.paused()
	f.Send(f.ada, d.ID, documentstest.Typing(1, "two"))
	f.paused()
	sweep := func() documents.Removed {
		t.Helper()
		e := records.Expiry{Before: f.Now.Add(-day), Channel: f.channel}
		if _, err := f.Records.ExpireMessages(t.Context(), e); err != nil {
			t.Fatal(err)
		}
		return f.expire(e)
	}
	f.Now = f.Now.Add(30 * day)
	if got := sweep(); got != (documents.Removed{Pruned: 1}) {
		t.Errorf("removed %+v, want the history of one document", got)
	}
	if doc, left := f.there(d, reply); !doc || left != 2 {
		t.Errorf("the channel's document is there %v with %d messages", doc, left)
	}
	text, err := f.Service.Get(f.ada, d.ID)
	versions, _, versionsErr := f.Service.Versions(f.ada, d.ID, 0, 10)
	if err != nil || versionsErr != nil || text.Tree.Markdown(nil) == "" || len(versions) != 1 {
		t.Errorf("its text %q with %d versions: %v %v", text.Tree.Markdown(nil), len(versions), err, versionsErr)
	}
	next := f.Document(f.ada, f.channel, "Next")
	if _, err := f.Service.SetChannelDocument(f.ada, f.channel, next.ID); err != nil {
		t.Fatal(err)
	}
	if got := sweep(); got.Documents != 0 {
		t.Errorf("right after it was replaced: %+v", got)
	}
	f.Now = f.Now.Add(2 * day)
	if got := sweep(); got.Documents != 1 {
		t.Errorf("a period after it was replaced: %+v", got)
	}
	if doc, left := f.there(d, reply); doc || left != 0 {
		t.Errorf("the one before is there %v with %d messages", doc, left)
	}
	if doc, _ := f.there(next); !doc {
		t.Error("the channel's document went")
	}
}

// Without a period commits go after CommitsKept and versions stay; with one
// both follow it, and the newest version stays as the text still there.
func TestHistoryIsPruned(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, documentstest.Typing(0, "one"))
	f.paused()
	f.Send(f.ada, d.ID, documentstest.Typing(1, "two"))
	f.paused()
	f.Now = f.Now.Add(documents.CommitsKept + day)
	f.Send(f.ada, d.ID, documentstest.Typing(2, "three"))
	check := func(when string, first, versions int) {
		t.Helper()
		kept, _, err := f.Service.Versions(f.ada, d.ID, 0, 10)
		got, firstErr := f.Store.FirstCommit(t.Context(), d.ID)
		if err != nil || firstErr != nil || len(kept) != versions || got != first {
			t.Errorf("%s: %d versions, commits from %d, want %d and %d: %v %v", when, len(kept), got, versions, first, err, firstErr)
		}
	}
	f.expire()
	check("without a period", 3, 2)
	if _, _, err := f.Service.Commits(f.ada, d.ID, 1, 10); !errors.Is(err, documents.ErrBehind) {
		t.Errorf("a device away longer: %v", err)
	}
	f.expire(records.Expiry{Before: f.Now.Add(-day)})
	check("with one", 3, 1)
	f.paused()
	f.expire(records.Expiry{Before: f.Now.Add(-day)})
	check("once the next version is kept", 3, 1)
	if v, _, err := f.Service.Versions(f.ada, d.ID, 0, 10); err != nil || v[0].Version != 3 {
		t.Errorf("the version kept: %+v %v", v, err)
	}
}

// A demo visitor's documents go with their messages and channels, and
// their comments elsewhere with the message.
func TestAVisitorsDocumentsGo(t *testing.T) {
	f := newTeam(t)
	theirs, reply := f.replied("Theirs")
	d, c := f.commented()
	elsewhere := f.Channel(f.ben, "visit", chat.KindPrivate).ID
	inTheirs := f.Document(f.ben, elsewhere, "Visit")
	// The channel's document is no exception to an erasure.
	if _, err := f.Service.SetChannelDocument(f.ben, elsewhere, inTheirs.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.Service.EraseVisitor(t.Context(), []uuid.UUID{theirs.MessageID, reply, c.MessageID}, []uuid.UUID{elsewhere}); err != nil {
		t.Fatal(err)
	}
	for name, one := range map[string]documents.Text{"of the message": theirs, "of the channel": inTheirs} {
		if doc, left := f.there(one); doc || left != 0 {
			t.Errorf("the document %s is there %v with %d messages", name, doc, left)
		}
	}
	if doc, _ := f.there(d); !doc {
		t.Error("another's document went")
	}
	if left, err := f.Store.Comments(t.Context(), d.ID); err != nil || len(left) != 0 {
		t.Errorf("a comment outlives its message: %+v %v", left, err)
	}
}

// A document a hold keeps, here only by who created it, stays whole when a
// visitor's messages go: with the visitor's comment, in chat as well.
func TestAVisitorsCommentStaysOnAHeldDocument(t *testing.T) {
	f := newTeam(t)
	d, c := f.commented()
	plain := f.Post(f.ben, f.channel, "a message")
	f.Holds.Now = chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{f.adaID}, To: f.Now.Add(-day)}}
	erase := func() {
		t.Helper()
		trace, err := f.Records.VisitorTrace(t.Context(), f.benID)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Service.EraseVisitor(t.Context(), trace.Messages, trace.Created); err != nil {
			t.Fatal(err)
		}
		if err := f.Records.EraseVisitor(t.Context(), f.benID); err != nil {
			t.Fatal(err)
		}
	}
	erase()
	left, err := f.Store.Comments(t.Context(), d.ID)
	if doc, messages := f.there(d, c.MessageID); err != nil || !doc || messages != 2 || len(left) != 1 {
		t.Errorf("held, yet there is the document %v with %d messages and %d comments: %v", doc, messages, len(left), err)
	}
	if _, err := f.Stack.Store.MessageByID(t.Context(), plain.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the visitor's other message stayed: %v", err)
	}
	f.Holds.Now = nil
	erase()
	left, err = f.Store.Comments(t.Context(), d.ID)
	if doc, messages := f.there(d, c.MessageID); err != nil || !doc || messages != 1 || len(left) != 0 {
		t.Errorf("released, yet there is the document %v with %d messages and %d comments: %v", doc, messages, len(left), err)
	}
}

// lateReply is chat's answer on holds where one comes to cover the thread
// just before it is locked, as by a reply that was under way.
type lateReply struct {
	*records.Service
	before func()
}

func (l lateReply) LockThread(ctx context.Context, root uuid.UUID) (bool, error) {
	l.before()
	return l.Service.LockThread(ctx, root)
}

// A deletion that learns of a hold only once the thread is locked leaves
// the document and records nothing.
func TestADeletionAsksTheHoldsWithTheThreadLocked(t *testing.T) {
	late := &lateReply{}
	f := newTeam(t, documents.WithRecords(late))
	d := f.Document(f.ada, f.channel, "Plan")
	late.Service, late.before = f.Records, func() { f.Holds.Now = chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{f.channel}}} }
	before := len(f.Audit.Entries())
	if err := f.Service.Delete(f.ada, d.ID); !errors.Is(err, documents.ErrKept) {
		t.Errorf("deleted: %v", err)
	}
	if doc, left := f.there(d); !doc || left != 1 {
		t.Errorf("the document is there %v with %d messages", doc, left)
	}
	if e := f.Audit.Entries(); len(e) != before {
		t.Errorf("on record: %+v", e[before:])
	}
}

// erased are identity's answers on erased accounts.
type erased []uuid.UUID

func (e erased) ErasedAfter(_ context.Context, after uuid.UUID, _ int) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(e), func(id uuid.UUID) bool { return id.Compare(after) <= 0 }), nil
}

func (e erased) AccountsOf(context.Context, []uuid.UUID) ([]identity.User, error) { return nil, nil }

// An erasure keeps the name on a held document and finishes once no hold
// covers it.
func TestAnErasureWaitsForTheHold(t *testing.T) {
	f := newTeam(t)
	held := f.Document(f.ada, f.channel, "Held")
	f.Send(f.ada, held.ID, documentstest.Typing(0, "hello"))
	f.paused()
	free := f.Document(f.ada, f.Channel(f.ada, "free", chat.KindPrivate).ID, "Free")
	f.Holds.Now = chat.Held{{Channels: []uuid.UUID{f.channel}}}
	kept, err := f.Service.ErasePerson(t.Context(), f.adaID)
	if err != nil || kept != 1 {
		t.Fatalf("kept %d: %v", kept, err)
	}
	check := func(when string, want []uuid.UUID) {
		t.Helper()
		got, err := f.Store.NamingAfter(t.Context(), []uuid.UUID{f.adaID}, uuid.UUID{}, 10)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s the name is on %v, want %v (not on %s): %v", when, got, want, free.ID, err)
		}
	}
	check("while held", []uuid.UUID{held.ID})
	if err := f.Service.ForgetErased(t.Context(), erased{f.adaID}); err != nil {
		t.Fatal(err)
	}
	check("after a sweep under the hold", []uuid.UUID{held.ID})
	f.Holds.Now = nil
	if err := f.Service.ForgetErased(t.Context(), erased{f.adaID}); err != nil {
		t.Fatal(err)
	}
	check("once released", []uuid.UUID{})
}

// Without chat's answer on holds nothing is removed.
func TestNothingGoesWithoutAnAnswerOnHolds(t *testing.T) {
	f := newTeam(t, documents.WithRecords(nil))
	d := f.Document(f.ada, f.channel, "Plan")
	f.Now = f.Now.Add(30 * day)
	if n, err := f.Service.Expire(t.Context(), f.Now, []records.Expiry{{Before: f.Now}}); err == nil || n.Documents != 0 {
		t.Errorf("expired %+v: %v", n, err)
	}
	if err := f.Service.Delete(f.ada, d.ID); err == nil {
		t.Error("deleted")
	}
	if doc, _ := f.there(d); !doc {
		t.Error("the document is gone")
	}
}

// heldLines are the lines of hold's export of the channel, and what each is.
func (f team) heldLines(hold chat.Hold) (lines []documents.HeldLine, kinds []string) {
	f.T.Helper()
	for l, err := range f.Service.HeldLines(f.T.Context(), hold, f.channel, documents.HeldAfter{}) {
		if err != nil {
			f.T.Fatal(err)
		}
		kind := "commit"
		switch {
		case l.Document != nil:
			kind = "document"
		case l.Version != nil:
			kind = "version"
		case l.Edit != nil:
			kind = "edit"
		}
		lines, kinds = append(lines, l), append(kinds, kind)
	}
	return lines, kinds
}

// A hold's export has a document it covers with every version and commit.
func TestAHoldsExportHasTheDocuments(t *testing.T) {
	f := newTeam(t)
	d, c := f.commented()
	f.paused()
	start := f.Now
	f.Now = f.Now.Add(day)
	f.Send(f.ada, d.ID, documentstest.Typing(1, "Oh, "))
	f.Document(f.ada, f.channel, "Later")
	for name, tc := range map[string]struct {
		hold chat.Hold
		want []string
	}{
		"by channel, until then": {chat.Hold{Channels: []uuid.UUID{f.channel}, To: start}, []string{"document", "version", "commit", "commit"}},
		"by channel":             {chat.Hold{Channels: []uuid.UUID{f.channel}}, []string{"document", "document", "version", "commit", "commit"}},
		"by a reply":             {chat.Hold{Custodians: []uuid.UUID{f.benID}, To: start}, []string{"document", "version", "commit", "commit"}},
		"someone else's":         {chat.Hold{Custodians: []uuid.UUID{f.eveID}}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if _, got := f.heldLines(tc.hold); !slices.Equal(got, tc.want) {
				t.Errorf("lines %v, want %v", got, tc.want)
			}
		})
	}
	lines, _ := f.heldLines(chat.Hold{Custodians: []uuid.UUID{f.benID}})
	if got := lines[0].Document; got.ID != d.ID || len(got.Comments) != 1 || got.Comments[0].MessageID != c.MessageID || got.Markdown == "" {
		t.Errorf("the document: %+v", got)
	}
	channels, err := f.Service.HeldConversations(t.Context(), chat.Hold{Custodians: []uuid.UUID{f.adaID}})
	if err != nil || !slices.Equal(channels, []uuid.UUID{f.channel}) {
		t.Errorf("conversations: %v %v", channels, err)
	}
}

// Automation's edits go with the versions of their time, with the text they
// replaced or suggest. A hold keeps them, also a suggestion a person rejects
// meanwhile, which nobody but its export shows.
func TestEditsFollowRetentionAndHolds(t *testing.T) {
	f := newDesk(t)
	f.edit(f.bot, f.forAda(), documents.BlockEdit{Op: documents.OpReplace, Block: f.block(1), Markdown: "eins"})
	f.proposes()
	waits := f.edit(f.bot, f.forAda(), documents.BlockEdit{Op: documents.OpReplace, Block: f.block(2), Markdown: "zwei"})
	hold := chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{f.channel}}
	f.Holds.Now = chat.Held{hold}
	if err := f.Service.Reject(f.ada, waits.EditID); err != nil {
		t.Fatal(err)
	}
	if all := f.edits(); len(all) != 1 || all[0].ID == waits.EditID {
		t.Errorf("shown once rejected: %+v", all)
	}
	f.Now = f.Now.Add(2 * day)
	f.Send(f.ben, f.doc, documentstest.Typing(1, "0 "))
	expiry := records.Expiry{Before: f.Now.Add(-day)}
	f.expire(expiry)
	exported := func() []documents.HeldEdit {
		var out []documents.HeldEdit
		lines, _ := f.heldLines(hold)
		for _, l := range lines {
			if l.Edit != nil {
				out = append(out, *l.Edit)
			}
		}
		return out
	}
	got := exported()
	i := slices.IndexFunc(got, func(e documents.HeldEdit) bool { return e.ID == waits.EditID })
	if len(got) != 2 || i < 0 || !got[i].Rejected || len(got[i].Changes) != 1 || got[i].Changes[0].Before != "two" || got[i].Changes[0].After != "zwei" {
		t.Fatalf("exported: %+v", got)
	}
	f.Holds.Now = nil
	if n := f.expire(expiry); n.Pruned != 1 || len(exported()) != 0 {
		t.Errorf("released: %+v, left %+v", n, exported())
	}
}
