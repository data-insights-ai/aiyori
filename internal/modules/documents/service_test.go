// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

// team is a private channel of ada, who owns it, and ben, with eve
// outside.
type team struct {
	*documentstest.Harness
	ada, ben, eve       context.Context
	adaID, benID, eveID uuid.UUID
	channel             uuid.UUID
}

func newTeam(t *testing.T, opts ...documents.Option) team {
	t.Helper()
	h := documentstest.NewHarness(t, opts...)
	f := team{Harness: h}
	f.ada, f.adaID = h.Member()
	f.ben, f.benID = h.Member()
	f.eve, f.eveID = h.Member()
	f.channel = h.Channel(f.ada, "plans", chat.KindPrivate).ID
	h.Joined(f.ada, f.channel, f.benID)
	return f
}

// A new document is empty, has a message of its author's that mentions
// nobody, tells the conversation's screens and is on record.
func TestADocumentIsCreatedWithItsMessage(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "  Plan for\n<@channel> ")
	if d.Title != "Plan for <@channel>" || d.Version != 0 || d.CreatedBy != f.adaID || d.Tree.Markdown(nil) != "" {
		t.Errorf("created: %+v %q", d.Document, d.Tree.Markdown(nil))
	}
	m, err := f.Stack.Service.Message(f.ben, d.MessageID)
	if err != nil || m.AuthorID != f.adaID || m.ChannelID != f.channel || m.Markdown != mentions.Escape(d.Title) || m.Markdown == d.Title {
		t.Errorf("its message: %+v %v", m, err)
	}
	if e := f.Store.Events(); len(e) != 1 || e[0] != (documents.Event{ChannelID: f.channel, DocumentID: d.ID, Change: documents.Created}) {
		t.Errorf("events: %+v", e)
	}
	recorded := slices.ContainsFunc(f.Audit.Entries(), func(e audit.Entry) bool {
		return e.Action == audit.DocumentCreated && e.Actor == f.adaID && e.Details["documentId"] == d.ID.String()
	})
	if !recorded {
		t.Errorf("audit: %+v", f.Audit.Entries())
	}
}

func TestWhatADocumentIsRefusedFor(t *testing.T) {
	f := newTeam(t)
	sealed := f.Channel(f.ada, "sealed", chat.KindPrivate).ID
	f.Stack.Store.SetEncrypted(sealed)
	for name, c := range map[string]struct {
		ctx     context.Context
		channel uuid.UUID
		title   string
		want    error
	}{
		"no title":                   {f.ada, f.channel, " \n ", documents.ErrInvalidInput},
		"a title too long":           {f.ada, f.channel, strings.Repeat("ä", documents.MaxTitle+1), documents.ErrInvalidInput},
		"a title PostgreSQL refuses": {f.ada, f.channel, "a\x00b", documents.ErrInvalidInput},
		"someone outside":            {f.eve, f.channel, "Plan", chat.ErrNotFound},
		"an encrypted conversation":  {f.ada, sealed, "Plan", documents.ErrConflict},
		"no caller":                  {t.Context(), f.channel, "Plan", identity.ErrUnauthenticated},
	} {
		_, err := f.Service.Create(c.ctx, c.channel, c.title)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if n := len(f.Store.Events()); n != 0 {
		t.Errorf("%d events of refused documents", n)
	}
}

// Someone outside finds no document, by any way to it.
func TestADocumentIsNotFoundOutsideItsConversation(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	for name, call := range map[string]func() error{
		"get":     func() error { _, err := f.Service.Get(f.eve, d.ID); return err },
		"rename":  func() error { _, err := f.Service.Rename(f.eve, d.ID, "Mine"); return err },
		"delete":  func() error { return f.Service.Delete(f.eve, d.ID) },
		"commits": func() error { _, _, err := f.Service.Commits(f.eve, d.ID, 0, 10); return err },
		"send":    func() error { _, err := f.Service.Send(f.eve, d.ID, documentstest.Typing(0, "x")); return err },
	} {
		if err := call(); !errors.Is(err, documents.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.Service.List(f.eve, f.channel, uuid.UUID{}, 10); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("list: %v", err)
	}
}

func TestADocumentIsListedAndRenamed(t *testing.T) {
	f := newTeam(t)
	first, second := f.Document(f.ada, f.channel, "Plan"), f.Document(f.ben, f.channel, "Budget")
	page, err := f.Service.List(f.ben, f.channel, uuid.UUID{}, 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != second.ID || page.Next != second.ID {
		t.Fatalf("first page: %+v %v", page, err)
	}
	page, err = f.Service.List(f.ben, f.channel, page.Next, 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != first.ID || page.Next != (uuid.UUID{}) {
		t.Errorf("second page: %+v %v", page, err)
	}
	d, err := f.Service.Rename(f.ben, first.ID, "Roadmap")
	if err != nil || d.Title != "Roadmap" || d.UpdatedBy != f.benID || d.CreatedBy != f.adaID {
		t.Errorf("renamed: %+v %v", d, err)
	}
}

// Who created it and who manages the conversation delete a document; its
// message goes with it, and nothing deletes the message alone.
func TestDeletingADocumentTakesItsMessage(t *testing.T) {
	f := newTeam(t)
	bens, adas := f.Document(f.ben, f.channel, "Ben's"), f.Document(f.ada, f.channel, "Ada's")
	if err := f.Service.Delete(f.ben, adas.ID); !errors.Is(err, documents.ErrForbidden) {
		t.Errorf("another member's: %v", err)
	}
	if err := f.Messages.Delete(f.ben, bens.MessageID); !errors.Is(err, chat.ErrAttached) || !errors.Is(err, chat.ErrConflict) {
		t.Errorf("the message of a live document: %v", err)
	}
	f.Agents[f.benID] = true
	if err := f.Service.Delete(f.ben, bens.ID); !errors.Is(err, documents.ErrForbidden) {
		t.Errorf("by an agent: %v", err)
	}
	f.Agents[f.benID] = false
	for name, c := range map[string]struct {
		ctx context.Context
		d   documents.Text
	}{"its author": {f.ada, adas}, "the owner": {f.ada, bens}} {
		if err := f.Service.Delete(c.ctx, c.d.ID); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		m, err := f.Stack.Service.Message(f.ada, c.d.MessageID)
		if !errors.Is(err, chat.ErrNotFound) && !m.Deleted() {
			t.Errorf("%s: the message is still there: %+v %v", name, m, err)
		}
		if _, err := f.Service.Get(f.ada, c.d.ID); !errors.Is(err, documents.ErrNotFound) {
			t.Errorf("%s: read after: %v", name, err)
		}
	}
}

// The policy decides who creates and how many; the operator's ceiling
// holds whatever the policy says.
func TestThePolicyBoundsDocuments(t *testing.T) {
	ceilings := documents.DefaultCeilings
	ceilings.PerConversation = 2
	f := newTeam(t, documents.WithCeilings(ceilings))
	admin, _ := f.Person(identity.RoleAdmin)
	p, err := f.Service.Policy(admin)
	if err != nil || p != documents.DefaultPolicy() {
		t.Fatalf("the default: %+v %v", p, err)
	}
	p.Creators = documents.CreatorsManagers
	if _, err := f.Service.SetPolicy(admin, p); !errors.Is(err, documents.ErrInvalidInput) {
		t.Errorf("above the ceiling: %v", err)
	}
	p.Limits.PerConversation = 2
	if _, err := f.Service.SetPolicy(f.ada, p); !errors.Is(err, documents.ErrForbidden) {
		t.Errorf("set by a member: %v", err)
	}
	set, err := f.Service.SetPolicy(admin, p)
	if err != nil || set.Version != 1 {
		t.Fatalf("set: %+v %v", set, err)
	}
	// A member reads what holds, not who set it.
	want := set
	want.UpdatedBy, want.UpdatedAt = uuid.UUID{}, time.Time{}
	read, err := f.Service.Policy(f.ben)
	if err != nil || read != want || set.UpdatedBy == (uuid.UUID{}) {
		t.Errorf("read by a member: %+v %v, want %+v", read, err, want)
	}
	if _, err := f.Service.SetPolicy(admin, p); !errors.Is(err, documents.ErrStale) {
		t.Errorf("set from the old version: %v", err)
	}
	if _, err := f.Service.Create(f.ben, f.channel, "Plan"); !errors.Is(err, documents.ErrForbidden) {
		t.Errorf("created by a member: %v", err)
	}
	// So in an encrypted channel, whose documents the devices create.
	vault := f.Channel(f.ada, "vault", chat.KindPrivate).ID
	f.Joined(f.ada, vault, f.benID)
	f.Encrypted(vault)
	if _, err := f.Service.CreateSealed(f.ben, vault, f.NewSealed(1)); !errors.Is(err, documents.ErrForbidden) {
		t.Errorf("a sealed one created by a member: %v", err)
	}
	if _, err := f.Service.CreateSealed(f.ada, vault, f.NewSealed(1)); err != nil {
		t.Errorf("a sealed one created by an owner: %v", err)
	}
	f.Document(f.ada, f.channel, "One")
	f.Document(f.ada, f.channel, "Two")
	if _, err := f.Service.Create(f.ada, f.channel, "Three"); !errors.Is(err, documents.ErrConflict) {
		t.Errorf("one too many: %v", err)
	}
}

func TestAPersonsDocumentsAreExportedAndErased(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, documentstest.Typing(0, "hello"))
	f.Send(f.ben, d.ID, documentstest.Typing(1, "oh "))
	created, err := f.Service.CreatedBy(t.Context(), f.adaID)
	if err != nil || len(created) != 1 || created[0].ID != d.ID {
		t.Errorf("export: %+v %v", created, err)
	}
	kept, err := f.Service.ErasePerson(t.Context(), f.adaID)
	if err != nil || kept != 0 {
		t.Fatalf("kept %d: %v", kept, err)
	}
	got, err := f.Service.Get(f.ben, d.ID)
	if err != nil || got.CreatedBy != (uuid.UUID{}) || got.Tree.Markdown(nil) != "oh hello" {
		t.Errorf("after: %+v %q %v", got.Document, got.Tree.Markdown(nil), err)
	}
}
