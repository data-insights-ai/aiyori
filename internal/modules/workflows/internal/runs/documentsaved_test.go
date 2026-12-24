// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

const documentFlow = `{"trigger":{"kind":"recordChanged","change":"documentUpdated"},` +
	`"steps":[{"id":"p","kind":"post","thread":"none","text":"Updated: {{trigger.text}}"}]}`

// fakeDocuments are documents as the trigger reads them: each for whoever
// reads its channel.
type fakeDocuments struct {
	chat *fakeChat
	docs []documents.Document
}

func (f *fakeDocuments) Document(ctx context.Context, id uuid.UUID) (documents.Document, error) {
	for _, d := range f.docs {
		if d.ID != id {
			continue
		}
		if _, err := f.chat.Channel(ctx, d.ChannelID); err == nil {
			return d, nil
		}
	}
	return documents.Document{}, documents.ErrNotFound
}

// withDocument gives the world's runs a document of the channel.
func (w *world) withDocument() (*fakeDocuments, runs.SavedDocument) {
	d := documents.Document{ID: uuid.NewV7(), ChannelID: w.channel, MessageID: uuid.NewV7(), Title: "Plan"}
	f := &fakeDocuments{chat: w.chat, docs: []documents.Document{d}}
	w.runs = runs.NewService(runs.Ports{
		Store: w.store, Definitions: w.defs, Chat: w.chat, Labels: w.labels, Accounts: w.accounts, Audit: w.audit,
		Reminders: w.reminders, Record: w.record, Documents: f, Now: func() time.Time { return w.now },
	})
	return f, runs.SavedDocument{ChannelID: w.channel, DocumentID: d.ID, Version: 4}
}

func (w *world) savedDocument(saved ...runs.SavedDocument) {
	w.t.Helper()
	for _, d := range saved {
		err := w.runs.DocumentSaved(context.Background(), d)
		if err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *world) runsOf(wf workflows.Workflow) []workflows.Run {
	w.t.Helper()
	list, err := w.store.Runs(context.Background(), wf.ID, uuid.UUID{}, uuid.UUID{}, 10)
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

// Each version kept starts one run, however often it is heard; the run
// keeps ids and reads the title when it acts.
func TestADocumentsVersionStartsARunOnce(t *testing.T) {
	w := newWorld(t)
	wf := w.create(documentFlow)
	other := w.create(`{"trigger":{"kind":"recordChanged","change":"changed"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	f, saved := w.withDocument()
	next := saved
	next.Version = 5
	w.savedDocument(saved, saved, next)
	f.docs[0].Title = "Budget"
	w.work()
	list := w.runsOf(wf)
	if len(list) != 2 || list[0].Data["trigger.document"] != saved.DocumentID.String() || list[0].Data["trigger.text"] != "" ||
		list[0].Data["trigger.message"] != f.docs[0].MessageID.String() || list[0].Depth != 0 {
		t.Errorf("runs %+v", list)
	}
	if n := len(w.runsOf(other)); n != 0 {
		t.Errorf("a trigger on entries heard a document %d times", n)
	}
	if !slices.ContainsFunc(w.chat.posted(), func(p post) bool { return p.text == "Updated: Budget" }) {
		t.Errorf("posted %v", w.chat.posted())
	}
}

// A document gone before it was heard starts nothing.
func TestADeletedDocumentStartsNothing(t *testing.T) {
	w := newWorld(t)
	wf := w.create(documentFlow)
	f, saved := w.withDocument()
	f.docs = nil
	w.savedDocument(saved)
	if list := w.runsOf(wf); len(list) != 0 {
		t.Errorf("runs %+v", list)
	}
}

// A version workflows wrote in starts runs one deeper, nothing past the
// limit, and none of the workflow that alone changed it.
func TestAVersionOfARunFiresDeeperAndNotItsOwnWorkflow(t *testing.T) {
	w := newWorld(t)
	writer, hearer := w.create(documentFlow), w.create(documentFlow)
	pol, err := w.defs.Effective(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, saved := w.withDocument()
	own := saved
	own.RunDepth, own.WorkflowID = new(0), writer.ID
	mixed := saved
	mixed.Version, mixed.RunDepth = 5, new(1) // a person wrote in it too
	deep := saved
	deep.Version, deep.RunDepth = 6, new(pol.Limits.RunDepth)
	w.savedDocument(own, mixed, deep)
	depths := func(wf workflows.Workflow) []int {
		var out []int
		for _, r := range w.runsOf(wf) {
			out = append(out, r.Depth)
		}
		slices.Sort(out)
		return out
	}
	if got := depths(writer); !slices.Equal(got, []int{2}) {
		t.Errorf("the writer runs at depths %v", got)
	}
	if got := depths(hearer); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("another workflow runs at depths %v", got)
	}
}

// An agent step hands over the title as it is when it acts, not by the
// document's message, which keeps the first one; a document gone gives none.
func TestAnAgentStepGetsTheDocumentsCurrentTitle(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*fakeDocuments)
		want   map[string]string
	}{
		"renamed": {func(f *fakeDocuments) { f.docs[0].Title = "Budget" }, map[string]string{"trigger.text": "Budget"}},
		"deleted": {func(f *fakeDocuments) { f.docs = nil }, map[string]string{}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.chat.join(w.channel, w.bot)
			w.create(`{"trigger":{"kind":"recordChanged","change":"documentUpdated"},"steps":[` +
				`{"id":"a","kind":"agent","agentId":"` + w.bot.String() + `","instruction":"Tell what is new in {{trigger.text}}"}]}`)
			f, saved := w.withDocument()
			w.savedDocument(saved)
			c.change(f)
			w.work()
			woken := w.chat.woken()
			if len(woken) != 1 || !maps.Equal(woken[0].Wake.Material, c.want) || len(woken[0].Wake.Messages) != 0 {
				t.Errorf("wakes %+v, want material %v", woken, c.want)
			}
		})
	}
}
