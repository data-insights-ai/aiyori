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
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

// entriesOnly brings the kind `entries`, and none for "Recently".
func entriesOnly() documents.Option {
	return documents.WithLiveBlocks(documents.NewLiveBlocks(func() []module.OfferedLiveBlock {
		return []module.OfferedLiveBlock{{
			On:   true,
			Kind: "entries", Operation: "listChannelEntries",
			Params: map[string]any{"type": "object", "required": []any{"channelId", "kind"}},
		}}
	}))
}

func headings(markdown string) []string {
	var out []string
	for line := range strings.Lines(markdown) {
		if h, ok := strings.CutPrefix(line, "## "); ok {
			out = append(out, strings.TrimSpace(h))
		}
	}
	return out
}

// Whoever opens the channel's document first creates it, in the
// workspace's language, with the sections whose live blocks exist; everyone
// after them opens the same one.
func TestAChannelsDocumentIsCreatedOnFirstUse(t *testing.T) {
	german := documents.WithLanguage(func(context.Context) (string, error) { return "de", nil })
	f := newTeam(t, entriesOnly(), german)
	_, err := f.Service.ChannelDocument(f.ada, f.channel)
	if !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("before anyone opened it: %v", err)
	}
	made, err := f.Service.OpenChannelDocument(f.ben, f.channel)
	if err != nil || made.CreatedBy != f.benID || made.Title != "plans" || !made.ChannelDocument {
		t.Fatalf("opened: %+v %v", made, err)
	}
	again, err := f.Service.OpenChannelDocument(f.ada, f.channel)
	if err != nil || again != made {
		t.Errorf("opened again: %+v %v", again, err)
	}
	text, err := f.Service.Get(f.ada, made.ID)
	if err != nil {
		t.Fatal(err)
	}
	md := f.Service.Markdown(text.Tree)
	if got := strings.Join(headings(md), ", "); got != "Zweck, Entscheidungen, Offene Fragen, Aufgaben, Links und Dateien" {
		t.Errorf("headings: %s", got)
	}
	if n := strings.Count(md, "[listChannelEntries](<aiyori:live/entries?channelId="+f.channel.String()); n != 3 {
		t.Errorf("%d blocks of entries in\n%s", n, md)
	}
	f.Send(f.ada, made.ID, documentstest.Typing(0, "x"))
}

// A release before the documents ran on the database a while and its
// retention removed the message of the channel's document. Whoever may
// post there opens it again as it was, under a new message.
func TestAChannelsDocumentWhoseMessageIsGoneOpensAgain(t *testing.T) {
	f := newTeam(t)
	made, err := f.Service.OpenChannelDocument(f.ada, f.channel)
	if err != nil {
		t.Fatal(err)
	}
	f.Send(f.ada, made.ID, documentstest.Typing(0, "kept"))
	if free, err := f.Records.RemoveThread(t.Context(), made.MessageID); err != nil || !free {
		t.Fatalf("remove its message: %v %v", free, err)
	}
	if _, err := f.Service.ChannelDocument(f.ben, f.channel); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("read without its message: %v", err)
	}
	if _, err := f.Service.CheckSection(f.ben, f.channel, documents.SectionPurpose, "Plans."); err != nil {
		t.Errorf("a section of it is checked: %v", err)
	}
	opened, err := f.Service.OpenChannelDocument(f.ben, f.channel)
	if err != nil || opened.ID != made.ID || opened.MessageID == made.MessageID || !opened.ChannelDocument || opened.CreatedBy != f.adaID {
		t.Fatalf("opened again: %+v %v", opened, err)
	}
	last := f.Store.Events()[len(f.Store.Events())-1]
	if last != (documents.Event{ChannelID: f.channel, DocumentID: made.ID, Version: 1, Change: documents.ChannelSet}) {
		t.Errorf("event: %+v", last)
	}
	text, err := f.Service.Get(f.ada, made.ID)
	if err != nil || !strings.Contains(f.Service.Markdown(text.Tree), "kept") {
		t.Errorf("its text: %v", err)
	}
	if again, err := f.Service.OpenChannelDocument(f.ada, f.channel); err != nil || again.MessageID != opened.MessageID {
		t.Errorf("opened once more: %+v %v", again, err)
	}
}

func TestWhoOpensAndSetsAChannelsDocument(t *testing.T) {
	f := newTeam(t)
	dm, err := f.Channels.OpenDirect(f.ada, []uuid.UUID{f.benID})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		ctx     context.Context
		channel uuid.UUID
		want    error
	}{
		"someone outside":       {f.eve, f.channel, chat.ErrNotFound},
		"a direct conversation": {f.ada, dm.ID, documents.ErrConflict},
	} {
		_, err := f.Service.OpenChannelDocument(c.ctx, c.channel)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	first, err := f.Service.OpenChannelDocument(f.ada, f.channel)
	if err != nil {
		t.Fatal(err)
	}
	other := f.Document(f.ada, f.channel, "Handbook")
	elsewhere := f.Document(f.ada, f.Channel(f.ada, "else", chat.KindPrivate).ID, "Else")
	for name, c := range map[string]struct {
		ctx  context.Context
		id   uuid.UUID
		want error
	}{
		"a member":                   {f.ben, other.ID, documents.ErrForbidden},
		"another channel's document": {f.ada, elsewhere.ID, documents.ErrNotFound},
		"none":                       {f.ada, uuid.NewV7(), documents.ErrNotFound},
	} {
		_, err := f.Service.SetChannelDocument(c.ctx, f.channel, c.id)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if err := f.Service.Delete(f.ada, first.ID); !errors.Is(err, documents.ErrConflict) {
		t.Errorf("deleting the channel's document: %v", err)
	}
	set, err := f.Service.SetChannelDocument(f.ada, f.channel, other.ID)
	if err != nil || !set.ChannelDocument {
		t.Fatalf("set: %+v %v", set, err)
	}
	now, err := f.Service.OpenChannelDocument(f.ben, f.channel)
	if err != nil || now.ID != other.ID {
		t.Errorf("the channel's now: %+v %v", now, err)
	}
	last := f.Store.Events()[len(f.Store.Events())-1]
	if last != (documents.Event{ChannelID: f.channel, DocumentID: other.ID, Change: documents.ChannelSet}) {
		t.Errorf("event: %+v", last)
	}
	entries := f.Audit.Entries()
	if e := entries[len(entries)-1]; e.Action != audit.DocumentChannelSet || e.Actor != f.adaID || e.Details["documentId"] != other.ID.String() {
		t.Errorf("audit: %+v", e)
	}
	if err := f.Service.Delete(f.ada, first.ID); err != nil {
		t.Errorf("deleting the one before: %v", err)
	}
}

// Only whoever may create documents creates the channel's.
func TestThePolicyHoldsForAChannelsDocument(t *testing.T) {
	f := newTeam(t)
	p := documents.DefaultPolicy()
	p.Creators = documents.CreatorsManagers
	if err := f.Store.SetPolicy(t.Context(), p, 0); err != nil {
		t.Fatal(err)
	}
	_, err := f.Service.OpenChannelDocument(f.ben, f.channel)
	if !errors.Is(err, documents.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	if _, err := f.Service.OpenChannelDocument(f.ada, f.channel); err != nil {
		t.Errorf("the owner: %v", err)
	}
	if _, err := f.Service.OpenChannelDocument(f.ben, f.channel); err != nil {
		t.Errorf("a member once it is there: %v", err)
	}
}

// Where the channel has no document of its own to write into, the check
// of a section says so as writing does.
func TestASectionIsCheckedWhereItCouldBeWritten(t *testing.T) {
	f := newTeam(t)
	dm, err := f.Channels.OpenDirect(f.ada, []uuid.UUID{f.benID})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Service.CheckSection(f.ada, dm.ID, documents.SectionPurpose, "Plans.")
	if !errors.Is(err, documents.ErrConflict) {
		t.Errorf("a direct conversation: %v", err)
	}
	_, err = f.Service.CheckSection(f.eve, f.channel, documents.SectionPurpose, "Plans.")
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("someone outside: %v", err)
	}
}

// Text goes under a heading of the layout only while nothing stands there,
// whatever language the heading is in.
func TestASectionOfTheChannelsDocumentIsFilledOnce(t *testing.T) {
	german := documents.WithLanguage(func(context.Context) (string, error) { return "de", nil })
	f := newTeam(t, entriesOnly(), german)
	writes, err := f.Service.CheckSection(f.ada, f.channel, documents.SectionPurpose, "Plans.")
	if err != nil || !writes {
		t.Fatalf("before the document exists: %v %v", writes, err)
	}
	got, err := f.Service.FillSection(f.ada, f.channel, documents.SectionPurpose, "Plans.\n\nAnd dates.")
	if err != nil || len(got.Blocks) != 2 || !got.Document.ChannelDocument {
		t.Fatalf("filled %+v %v", got, err)
	}
	read := func() string {
		text, err := f.Service.Get(f.ada, got.Document.ID)
		if err != nil {
			t.Fatal(err)
		}
		return f.Service.Markdown(text.Tree)
	}
	filled := read()
	if !strings.Contains(filled, "## Zweck\n\nPlans.\n\nAnd dates.\n\n## Entscheidungen") {
		t.Errorf("reads\n%s", filled)
	}
	writes, err = f.Service.CheckSection(f.ada, f.channel, documents.SectionPurpose, "Other.")
	if err != nil || writes {
		t.Errorf("with text: %v %v", writes, err)
	}
	again, err := f.Service.FillSection(f.ada, f.channel, documents.SectionPurpose, "Other.")
	if err != nil || len(again.Blocks) != 0 || read() != filled {
		t.Errorf("filled again: %+v %v\n%s", again, err, read())
	}
}

// addAfter writes text as ctx right after the document's block that reads
// after.
func (f team) addAfter(ctx context.Context, id uuid.UUID, after, text string) {
	f.T.Helper()
	d, err := f.Service.Get(ctx, id)
	if err != nil {
		f.T.Fatal(err)
	}
	blocks := f.Service.Outline(d.Tree)
	at := slices.IndexFunc(blocks, func(b documents.Block) bool { return b.Markdown == after })
	_, err = f.Service.Edit(ctx, documents.NewEdit{DocumentID: id, Ref: uuid.NewV7(), Edits: []documents.BlockEdit{
		{Op: documents.OpInsertAfter, Block: blocks[at].Name, Markdown: text},
	}})
	if err != nil {
		f.T.Fatal(err)
	}
}

// What FillSection wrote is named by the edit itself: not a paragraph
// someone adds there right after it, and also when the read after it
// fails. Taking those blocks out leaves the rest.
func TestWhatWasFilledIsNamedByItsOwnEdit(t *testing.T) {
	broken := errors.New("the store broke")
	for name, fails := range map[string]error{"read": nil, "a failed read": broken} {
		f := newTeam(t, entriesOnly())
		d, err := f.Service.OpenChannelDocument(f.ada, f.channel)
		if err != nil {
			t.Fatal(err)
		}
		before := len(f.Store.Events())
		f.Store.BeforeDocument = func() error {
			if len(f.Store.Events()) == before {
				return nil
			}
			f.Store.BeforeDocument = nil // the text is stored
			f.addAfter(f.ben, d.ID, "Plans.", "Ben's.")
			return fails
		}
		got, err := f.Service.FillSection(f.ada, f.channel, documents.SectionPurpose, "Plans.")
		if !errors.Is(err, fails) || len(got.Blocks) != 1 || got.Document.ID != d.ID {
			t.Fatalf("%s: filled %+v %v", name, got, err)
		}
		_, err = f.Service.Edit(f.ada, documents.NewEdit{DocumentID: d.ID, Ref: uuid.NewV7(), Edits: []documents.BlockEdit{
			{Op: documents.OpReplace, Block: got.Blocks[0]},
		}})
		if err != nil {
			t.Fatalf("%s: taken back: %v", name, err)
		}
		text, err := f.Service.Get(f.ada, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if md := f.Service.Markdown(text.Tree); !strings.Contains(md, "## Purpose\n\nBen's.\n\n## Decisions") {
			t.Errorf("%s: left\n%s", name, md)
		}
	}
}

// Only a document that is as its creator left it goes with DeleteUntouched.
func TestADocumentSomeoneTouchedIsNotDeletedWithIt(t *testing.T) {
	for name, c := range map[string]struct {
		touch func(f team, d documents.Text)
		gone  bool
	}{
		"untouched": {func(team, documents.Text) {}, true},
		"renamed": {func(f team, d documents.Text) {
			f.Now = f.Now.Add(time.Minute)
			if _, err := f.Service.Rename(f.ben, d.ID, "Other"); err != nil {
				t.Fatal(err)
			}
		}, false},
		"replied to": {func(f team, d documents.Text) {
			if _, err := f.Messages.Post(f.ben, f.channel, chat.NewMessage{Markdown: "Why?", ThreadRootID: d.MessageID}); err != nil {
				t.Fatal(err)
			}
		}, false},
		"the channel's": {func(f team, d documents.Text) {
			if _, err := f.Service.SetChannelDocument(f.ada, f.channel, d.ID); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		f := newTeam(t)
		d := f.Document(f.ada, f.channel, "Plan")
		c.touch(f, d)
		gone, err := f.Service.DeleteUntouched(f.ada, d.ID, d.UpdatedAt)
		if err != nil || gone != c.gone {
			t.Errorf("%s: %v %v", name, gone, err)
		}
		_, err = f.Service.Document(f.ada, d.ID)
		if errors.Is(err, documents.ErrNotFound) != c.gone {
			t.Errorf("%s: afterwards %v", name, err)
		}
	}
}

// A channel document that an automated run opens carries the run's mark on
// its message, as any message of the run does.
func TestAnAutomatedRunMarksTheChannelDocumentItOpens(t *testing.T) {
	f := newTeam(t, entriesOnly())
	mark := &chat.Automation{WorkflowID: uuid.NewV7(), Name: "Weekly"}
	by := chat.WorkflowRun{WorkflowID: mark.WorkflowID, ID: uuid.NewV7()}
	d, err := f.Service.OpenChannelDocumentIn(f.ada, f.channel, documents.Run{Automation: mark, PostedBy: by})
	if err != nil {
		t.Fatal(err)
	}
	m, err := f.Stack.Service.Message(f.ben, d.MessageID)
	if err != nil || m.Automation == nil || m.Automation.WorkflowID != mark.WorkflowID || m.Answer.WorkflowRun != by.ID {
		t.Errorf("message %+v of run %s, %v", m.Automation, m.Answer.WorkflowRun, err)
	}
}

// An encrypted channel has no channel document, and one a store named there
// all the same gets no message with its title once its own is gone.
func TestNoChannelDocumentIsPostedAnewInAnEncryptedChannel(t *testing.T) {
	f := newTeam(t)
	made, err := f.Service.OpenChannelDocument(f.ada, f.channel)
	if err != nil {
		t.Fatal(err)
	}
	if free, err := f.Records.RemoveThread(t.Context(), made.MessageID); err != nil || !free {
		t.Fatalf("remove its message: %v %v", free, err)
	}
	f.Stack.Store.SetEncrypted(f.channel)
	if _, err := f.Service.OpenChannelDocument(f.ada, f.channel); !errors.Is(err, documents.ErrConflict) {
		t.Errorf("opened: %v", err)
	}
	if d, err := f.Store.Document(t.Context(), made.ID); err != nil || d.MessageID != made.MessageID {
		t.Errorf("its message: %+v %v", d, err)
	}
}
