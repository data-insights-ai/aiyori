// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"context"
	"errors"
	"strings"
	"testing"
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

// A channel document that an automated run opens carries the run's mark on
// its message, as any message of the run does.
func TestAnAutomatedRunMarksTheChannelDocumentItOpens(t *testing.T) {
	f := newTeam(t, entriesOnly())
	mark := &chat.Automation{WorkflowID: uuid.NewV7(), Name: "Weekly"}
	d, err := f.Service.OpenChannelDocumentIn(f.ada, f.channel, documents.Run{Automation: mark})
	if err != nil {
		t.Fatal(err)
	}
	m, err := f.Stack.Service.Message(f.ben, d.MessageID)
	if err != nil || m.Automation == nil || m.Automation.WorkflowID != mark.WorkflowID {
		t.Errorf("message %+v %v", m.Automation, err)
	}
}
