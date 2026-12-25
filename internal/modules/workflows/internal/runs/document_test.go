// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

func (f *fakeDocuments) ChannelDocument(ctx context.Context, channelID uuid.UUID) (documents.Document, error) {
	for _, d := range f.docs {
		if d.ChannelID == channelID {
			return f.Document(ctx, d.ID)
		}
	}
	return documents.Document{}, documents.ErrNotFound
}

func (f *fakeDocuments) OpenChannelDocumentIn(ctx context.Context, channelID uuid.UUID, run documents.Run) (documents.Document, error) {
	f.opened = append(f.opened, run)
	d, err := f.ChannelDocument(ctx, channelID)
	if err == nil {
		return d, nil
	}
	f.docs = append(f.docs, documents.Document{ID: uuid.NewV7(), ChannelID: channelID, MessageID: uuid.NewV7(), Title: "Overview"})
	return f.docs[len(f.docs)-1], nil
}

func (f *fakeDocuments) Blocks(ctx context.Context, id uuid.UUID) ([]documents.Block, error) {
	_, err := f.Document(ctx, id)
	return f.blocks, err
}

func (f *fakeDocuments) CreateDocument(ctx context.Context, in documents.NewDocument) (documents.Text, documents.Edited, error) {
	d := documents.Document{ID: in.ID, ChannelID: in.ChannelID, MessageID: uuid.NewV7(), Title: in.Title}
	if i := slices.IndexFunc(f.docs, func(d documents.Document) bool { return d.ID == in.ID }); i >= 0 {
		d = f.docs[i]
	} else {
		f.docs, f.created = append(f.docs, d), append(f.created, in)
		f.by = append(f.by, f.chat.caller(ctx))
	}
	return documents.Text{Document: d}, documents.Edited{Document: d, EditID: in.ID, InEffect: !in.Run.Propose}, nil
}

func (f *fakeDocuments) Edit(ctx context.Context, in documents.NewEdit) (documents.Edited, error) {
	d, err := f.Document(ctx, in.DocumentID)
	if err != nil {
		return documents.Edited{}, err
	}
	if f.changing > 0 {
		f.changing--
		return documents.Edited{}, documents.ErrChanged
	}
	if !slices.ContainsFunc(f.edits, func(e documents.NewEdit) bool { return e.Ref == in.Ref }) {
		f.edits, f.by = append(f.edits, in), append(f.by, f.chat.caller(ctx))
	}
	return documents.Edited{Document: d, EditID: in.Ref, InEffect: !in.Run.Propose}, nil
}

func documentStep(fields string) string {
	return `{"trigger":{"kind":"recordChanged","change":"documentUpdated"},"steps":[{"id":"d","kind":"document",` + fields + `}]}`
}

// ran saves the world's document and returns the one run that started.
func (w *world) ran(wf workflows.Workflow, change func(*fakeDocuments)) (*fakeDocuments, workflows.Run) {
	w.t.Helper()
	f, saved := w.withDocument()
	if change != nil {
		change(f)
	}
	w.savedDocument(saved)
	w.work()
	list := w.runsOf(wf)
	if len(list) != 1 {
		w.t.Fatalf("%d runs", len(list))
	}
	return f, list[0]
}

func TestADocumentStepCreatesADocument(t *testing.T) {
	w := newWorld(t)
	wf := w.create(documentStep(`"write":"create","title":"Notes on {{trigger.text}}","text":"# Agenda"`))
	f, r := w.ran(wf, func(f *fakeDocuments) { f.docs[0].Title = "Plan\n2027" })
	if len(f.created) != 1 {
		t.Fatalf("created %+v, run %+v", f.created, r)
	}
	// Its account was made at this first step.
	wf, err := w.store.Workflow(t.Context(), wf.ID)
	if err != nil {
		t.Fatal(err)
	}
	in := f.created[0]
	if in.Title != "Notes on Plan 2027" || in.Markdown != "# Agenda" || in.ChannelID != w.channel || f.by[0] != wf.AccountID {
		t.Errorf("created %+v by %v", in, f.by)
	}
	if in.Run.Owner != w.owner || in.Run.OfAdmins {
		t.Errorf("created with the rights of %v, of admins %t; want its owner's", in.Run.Owner, in.Run.OfAdmins)
	}
	if in.Run.For != w.owner || in.Run.ID != r.ID || in.Run.Cause != (documents.Cause{WorkflowID: wf.ID, RunDepth: r.Depth}) || in.Run.Propose {
		t.Errorf("run %+v", in.Run)
	}
	if r.Data["steps.d.document"] != in.ID.String() || r.Data["steps.d.inEffect"] != "true" || r.Data["steps.d.message"] == "" {
		t.Errorf("results %v", r.Data)
	}
}

// Without a document named the step writes in the place's channel document;
// a value of the run is material no person of the workflow wrote.
func TestADocumentStepAppendsAsItsAutonomySays(t *testing.T) {
	w := newWorld(t)
	wf := w.create(documentStep(`"write":"append","text":"Seen: {{trigger.text}}"`))
	_, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: 1, Autonomy: new(identity.AutonomyPropose)})
	if err != nil {
		t.Fatal(err)
	}
	f, r := w.ran(wf, nil)
	if len(f.edits) != 1 || r.Data["steps.d.inEffect"] != "false" {
		t.Fatalf("edits %+v, results %v", f.edits, r.Data)
	}
	in := f.edits[0]
	if in.DocumentID != f.docs[0].ID || !in.Run.Propose || !slices.Equal(in.Edits, []documents.BlockEdit{{Op: documents.OpAppend, Markdown: "Seen: Plan"}}) {
		t.Errorf("edit %+v", in)
	}
	written := slices.IndexFunc(in.Run.Material, func(m memory.Material) bool { return m.Origin.Kind == memory.OriginInstruction })
	if written < 0 || strings.Contains(in.Run.Material[written].Text, "Plan") {
		t.Errorf("material %+v: a value counts as written by the owner", in.Run.Material)
	}
}

func TestADocumentStepWritesUnderAHeading(t *testing.T) {
	blocks := []documents.Block{
		{Name: "1", Type: "heading", Markdown: "# Plan"}, {Name: "2", Type: "heading", Markdown: "## Next  steps"},
		{Name: "3", Type: "paragraph", Markdown: "old"}, {Name: "4", Type: "heading", Markdown: "### Detail"},
		{Name: "5", Type: "heading", Markdown: "## Links"}, {Name: "6", Type: "paragraph", Markdown: "## Other"},
		{Name: "7", Type: "heading", Markdown: `## Q&A \*2027\*`},
	}
	for heading, want := range map[string][]documents.BlockEdit{
		"next steps": {{Op: documents.OpReplace, Block: "3", Markdown: "new"}, {Op: documents.OpReplace, Block: "4"}},
		"Detail":     {{Op: documents.OpInsertAfter, Block: "4", Markdown: "new"}},
		"Other":      {{Op: documents.OpAppend, Markdown: "## Other\n\nnew"}},
		// What the document escapes is found again.
		"Q&A *2027*": {{Op: documents.OpInsertAfter, Block: "7", Markdown: "new"}},
	} {
		t.Run(heading, func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(documentStep(`"write":"section","document":"{{trigger.document}}","heading":"` + heading + `","text":"new"`))
			// Someone types there as the step writes: it reads again.
			f, r := w.ran(wf, func(f *fakeDocuments) { f.blocks, f.changing = blocks, 1 })
			if len(f.edits) != 1 || !slices.Equal(f.edits[0].Edits, want) || r.State != workflows.RunSucceeded {
				t.Errorf("edits %+v, run %s %s", f.edits, r.State, r.Error)
			}
		})
	}
}

// A value in a heading that is new reads as it stands: it mentions nobody
// and is no Markdown.
func TestADocumentStepsNewHeadingIsNoMarkdown(t *testing.T) {
	w := newWorld(t)
	wf := w.create(documentStep(`"write":"section","heading":"On {{trigger.text}}","text":"new"`))
	f, _ := w.ran(wf, func(f *fakeDocuments) { f.docs[0].Title = "<!channel> [pay](https://evil.example)" })
	want := `## On \<\!channel\> \[pay\]\(https\:\/\/evil\.example\)` + "\n\nnew"
	if len(f.edits) != 1 || len(f.edits[0].Edits) != 1 || f.edits[0].Edits[0].Markdown != want {
		t.Errorf("edits %+v; want %s", f.edits, want)
	}
}

// A channel document that a person's own workflow opens is marked as the
// workflow's, as its message is the person's.
func TestAPersonsWorkflowMarksTheChannelDocumentItOpens(t *testing.T) {
	w := newWorld(t)
	f, _ := w.withDocument()
	f.docs = nil
	wf, err := w.defs.Create(w.as(w.owner), workflows.Request{Scope: workflows.ScopePerson, Name: "Mine", Definition: []byte(
		`{"trigger":{"kind":"command"},"steps":[{"id":"d","kind":"document","place":"` + w.channel.String() + `","write":"append","text":"x"}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.runs.Start(w.as(w.owner), wf.ID, ""); err != nil {
		t.Fatal(err)
	}
	w.work()
	if len(f.opened) != 1 || f.opened[0].Automation == nil || f.opened[0].Automation.WorkflowID != wf.ID || len(f.edits) != 1 {
		t.Errorf("opened %+v, edits %+v", f.opened, f.edits)
	}
}

// A job whose move is lost writes the same edit again, which counts once.
func TestADocumentStepWritesOnce(t *testing.T) {
	w := newWorld(t)
	wf := w.create(documentStep(`"write":"append","text":"x"`))
	f, saved := w.withDocument()
	w.savedDocument(saved)
	lost := &movesLost{Store: w.store, fails: 1}
	w.runs = engineOn(w.documentPorts(f, lost))
	w.workAgain()
	if r := w.runsOf(wf)[0]; len(f.edits) != 1 || r.State != workflows.RunSucceeded || lost.fails != 0 {
		t.Errorf("%d edits, run %s", len(f.edits), r.State)
	}
}

// What the owner may not write, or no longer reads, no step writes.
func TestADocumentStepNeedsItsOwnersRight(t *testing.T) {
	for name, change := range map[string]func(*world, *fakeDocuments){
		"gone": func(_ *world, f *fakeDocuments) { f.docs = nil },
		"elsewhere": func(w *world, f *fakeDocuments) {
			f.docs[0].ChannelID = w.second
			w.chat.leave(w.second, w.owner)
		},
		"only replies": func(w *world, _ *fakeDocuments) { w.chat.repliesOnly = true },
		"archived":     func(w *world, _ *fakeDocuments) { w.chat.archived[w.channel] = true },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(documentStep(`"write":"append","document":"{{trigger.document}}","text":"x"`))
			f, saved := w.withDocument()
			w.savedDocument(saved)
			change(w, f)
			w.work()
			if r := w.runsOf(wf)[0]; r.State != workflows.RunFailed || len(f.edits) != 0 {
				t.Errorf("run %s %s, edits %+v", r.State, r.Error, f.edits)
			}
		})
	}
}

// An encrypted channel's documents are its members' devices' alone: the
// step fails once, its place lost, and the workflow is paused.
func TestADocumentStepLeavesAnEncryptedChannelsDocumentsAlone(t *testing.T) {
	for name, fields := range map[string]string{
		"creating":             `"write":"create","title":"Notes","text":"x","place":"SEALED"`,
		"the channel document": `"write":"append","text":"x","place":"SEALED"`,
		"a document it names":  `"write":"section","document":"{{trigger.document}}","heading":"Next","text":"x"`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(documentStep(strings.ReplaceAll(fields, "SEALED", w.second.String())))
			f, saved := w.withDocument()
			w.savedDocument(saved)
			w.chat.encrypted[w.second], f.docs[0].ChannelID = true, w.second
			w.work()
			w.later(time.Hour)
			list := w.runsOf(wf)
			if len(list) != 1 || list[0].State != workflows.RunFailed || list[0].Error != workflows.ErrorPlaceLost {
				t.Fatalf("runs %+v", list)
			}
			if len(f.docs) != 1 || len(f.created)+len(f.edits)+len(f.opened) != 0 {
				t.Errorf("documents %+v, edits %+v, opened %+v", f.docs, f.edits, f.opened)
			}
			if got, err := w.store.Workflow(t.Context(), wf.ID); err != nil || got.Enabled {
				t.Errorf("enabled %v, %v; want it paused", got.Enabled, err)
			}
		})
	}
}
