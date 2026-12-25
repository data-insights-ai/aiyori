// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

var newAssistant = applying.Choice{Owner: assistant.OwnerMe, Provider: "anthropic", Model: "claude-sonnet-5-5"}

func (w *world) dashboard() applying.Request {
	return applying.Request{TemplateID: "dashboard", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channel": w.channel.String(), "title": "Shop", "figure": "Orders", "about": "Orders of each day.",
	}}
}

func partOf(a applying.Applied, kind string) applying.AppliedPart {
	for _, p := range a.Parts {
		if p.Kind == kind {
			return p
		}
	}
	return applying.AppliedPart{}
}

// The preview shows who reads the data set and that its workflow waits for
// a person; applying puts the data set's id into the workflow that fills
// it and into the document that shows it.
func TestADashboardIsADocumentOnADataSetWhoseWorkflowWaits(t *testing.T) {
	w := newWorld(t)
	p, err := w.s.Preview(w.as(w.owner), w.dashboard())
	if err != nil || !p.Applicable() || len(p.Parts) != 5 {
		t.Fatalf("preview %+v %v", p, err)
	}
	set, flow, doc := p.Parts[2].DataSet, p.Parts[3].Workflow, p.Parts[4].Document
	if set == nil || set.Name != "Orders" || set.Audience != datasets.AudienceChannel || set.Key != "time" || len(set.Columns) != 3 {
		t.Errorf("the data set %+v", set)
	}
	if flow == nil || flow.Enabled || flow.Scope != workflows.ScopeChannel || !strings.Contains(string(flow.Definition), `"dataSet":{"example":"Orders"}`) {
		t.Errorf("the workflow %+v", flow)
	}
	if doc == nil || doc.Title != "Shop" || !doc.Writes || p.Parts[4].ChannelID != w.channel || strings.Contains(doc.Markdown, "params") {
		t.Errorf("the document %+v", doc)
	}
	a := w.apply(w.as(w.owner), w.dashboard())
	id := partOf(a, "dataset").ID
	created := w.flows.created[0]
	if *created.Enabled || !strings.Contains(string(created.Definition), `"dataSet":"`+id.String()+`"`) || w.sets.all[id].ChannelID != w.channel {
		t.Errorf("created %s, enabled %v; the data set %+v", created.Definition, *created.Enabled, w.sets.all[id])
	}
	text := w.docs.all[partOf(a, "document").ID]
	if text.ChannelID != w.channel || strings.Count(text.Markdown, "dataSetId="+id.String()) != 3 {
		t.Errorf("the document %+v", text)
	}
}

// Removing takes the document and the data set nobody used; one someone
// changed stays, with the data set it shows, and so do rows.
func TestRemovingADashboardLeavesWhatPeopleUsed(t *testing.T) {
	for name, c := range map[string]struct {
		use             func(w *world, a applying.Applied)
		document, table applying.Outcome
	}{
		"untouched": {func(*world, applying.Applied) {}, applying.Removed, applying.Removed},
		"a changed document": {func(w *world, a applying.Applied) {
			w.docs.touched = []uuid.UUID{partOf(a, "document").ID}
		}, applying.Kept, applying.Kept},
		"rows": {func(w *world, a applying.Applied) {
			v := w.sets.all[partOf(a, "dataset").ID]
			v.Rows = 1
			w.sets.all[v.ID] = v
		}, applying.Removed, applying.Kept},
		"a deleted document": {func(w *world, a applying.Applied) {
			delete(w.docs.all, partOf(a, "document").ID)
		}, applying.Gone, applying.Removed},
	} {
		w := newWorld(t)
		a := w.apply(w.as(w.owner), w.dashboard())
		c.use(w, a)
		parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := outcomes(parts); got["document"] != c.document || got["dataset"] != c.table || got["workflow"] != applying.Removed {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// What the caller cannot find while they do not read its channel may be
// there: removing stops and the applied template stays, until they read
// the channel again.
func TestRemovingOutsideTheChannelKeepsTheAppliedTemplate(t *testing.T) {
	for kind, take := range map[string]func(w *world, id uuid.UUID){
		"document": func(w *world, id uuid.UUID) { delete(w.docs.all, id) },
		"dataset":  func(w *world, id uuid.UUID) { delete(w.sets.all, id) },
		"workflow": func(w *world, id uuid.UUID) { w.flows.deleted = append(w.flows.deleted, id) },
	} {
		w := newWorld(t)
		a := w.apply(w.as(w.owner), w.dashboard())
		take(w, partOf(a, kind).ID) // out of the caller's sight
		delete(w.channels.members[w.channel], w.owner)
		_, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
		part, _ := errors.AsType[*templates.PartError](err)
		if part == nil || part.Kind != kind || !part.Removing || !errors.Is(err, chat.ErrNotFound) || w.store.Len() != 1 {
			t.Errorf("%s, outside: %v, %d stored", kind, err, w.store.Len())
		}
		w.channels.members[w.channel][w.owner] = chat.RoleOwner
		parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
		if err != nil || outcomes(parts)[kind] != applying.Gone || w.store.Len() != 0 {
			t.Errorf("%s, back again: %v %v", kind, outcomes(parts), err)
		}
	}
}

// One dashboard per figure: the figure is in the workflow's name, and a
// second one of a figure is refused before anything is created.
func TestASecondDashboardOfAFigureIsRefusedInThePreview(t *testing.T) {
	w := newWorld(t)
	w.apply(w.as(w.owner), w.dashboard())
	other := w.dashboard()
	other.Values["figure"] = "Returns"
	w.apply(w.as(w.owner), other)
	if got := []string{w.flows.created[0].Name, w.flows.created[1].Name}; !slices.Equal(got, []string{"Dashboard: Orders", "Dashboard: Returns"}) {
		t.Errorf("names %q", got)
	}
	before := w.assistants.count()
	p, err := w.s.Preview(w.as(w.owner), w.dashboard())
	if err != nil || p.Applicable() || p.Parts[3].Refusal == nil || p.Parts[3].Refusal.Code != applying.RefusedConflict {
		t.Fatalf("preview %+v %v", p, err)
	}
	_, err = w.s.Apply(w.as(w.owner), w.dashboard())
	if !errors.Is(err, workflows.ErrNameTaken) || w.assistants.count() != before || len(w.sets.all) != 2 {
		t.Errorf("applied: %v, %d assistants, %d data sets", err, w.assistants.count(), len(w.sets.all))
	}
}

// A document that cannot be written undoes the data set and the workflow.
func TestAFailedDocumentUndoesTheDashboard(t *testing.T) {
	w := newWorld(t)
	w.docs.fails = documents.ErrConflict
	_, err := w.s.Apply(w.as(w.owner), w.dashboard())
	if !errors.Is(err, documents.ErrConflict) || len(w.sets.all) != 0 || len(w.docs.all) != 0 || len(w.flows.deleted) != 1 {
		t.Errorf("%v; left %v, %v, deleted %v", err, w.sets.all, w.docs.all, w.flows.deleted)
	}
}

// purposeTemplate writes the channel's purpose.
const purposeTemplate = `id: welcome
version: 1
texts:
  en: &t
    title: Welcome
    summary: Writes the purpose.
    parameters: {channel: Channel}
  de: *t
  es: *t
parameters:
  - {name: channel, type: channel, example: Team channel}
parts:
  - {kind: agent, displayName: Buddy}
  - kind: document
    channelId: "{{params.channel}}"
    section: purpose
    markdown: What this channel is for.
`

// A section of the channel's document is written only while it is empty,
// the preview says which, and it stays when the template is removed.
func TestASectionIsFilledOnlyWhileItIsEmpty(t *testing.T) {
	r := applying.Request{TemplateID: "welcome", Version: 1, Assistant: newAssistant}
	for text, writes := range map[string]bool{"": true, "Ours.": false} {
		w := newWorldOf(t, fstest.MapFS{"welcome.yaml": {Data: []byte(purposeTemplate)}})
		w.docs.section, w.docs.channel = text, uuid.NewV7()
		r.Values = map[string]any{"channel": w.channel.String()}
		p, err := w.s.Preview(w.as(w.owner), r)
		if err != nil || !p.Applicable() || p.Parts[1].Document.Writes != writes || p.Parts[1].Document.Section != documents.SectionPurpose {
			t.Fatalf("preview %+v %v", p, err)
		}
		a := w.apply(w.as(w.owner), r)
		want := "What this channel is for."
		if !writes {
			want = text
		}
		if part := partOf(a, "document"); part.ID != w.docs.channel || part.Created || w.docs.section != want {
			t.Errorf("part %+v, section %q", part, w.docs.section)
		}
		parts, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{})
		if err != nil || outcomes(parts)["document"] != applying.Kept || w.docs.section != want {
			t.Errorf("removed %v %v, section %q", outcomes(parts), err, w.docs.section)
		}
	}
}

// A section written by an applying that fails after it is empty again.
func TestASectionWrittenBeforeAFailureIsTakenOut(t *testing.T) {
	w := newWorldOf(t, fstest.MapFS{"welcome.yaml": {Data: []byte(purposeTemplate)}})
	w.docs.channel, w.docs.late = uuid.NewV7(), errBroken
	_, err := w.s.Apply(w.as(w.owner), applying.Request{
		TemplateID: "welcome", Version: 1, Assistant: newAssistant, Values: map[string]any{"channel": w.channel.String()},
	})
	if !errors.Is(err, errBroken) || w.docs.section != "" {
		t.Errorf("%v, section %q", err, w.docs.section)
	}
}

// The weekly digest is the applier's own workflow, one per chosen channel:
// each reads its channel and writes to the applier's direct conversation
// with the assistant, which joins no channel. Each has the channel's name,
// also in its instruction, and a number once the applier has one of it.
func TestAWeeklyDigestIsAWorkflowOfTheApplierPerChannel(t *testing.T) {
	w := newWorldOf(t, definitions.FS)
	second := uuid.NewV7()
	w.channels.members[second] = map[uuid.UUID]chat.Role{w.member: chat.RoleMember}
	w.channels.called = map[uuid.UUID]string{second: "plans"}
	r := applying.Request{TemplateID: "weekly-digest", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channels": []any{w.channel.String(), second.String()}, "days": []any{"fri"}, "time": "15:00", "timeZone": "Europe/Vienna",
	}}
	p, err := w.s.Preview(w.as(w.member), r)
	if err != nil || !p.Applicable() || len(p.Parts) != 3 || !p.Parts[1].Workflow.Enabled || p.Parts[1].ChannelID != (uuid.UUID{}) {
		t.Fatalf("preview %+v %v", p, err)
	}
	w.apply(w.as(w.member), r)
	again, err := w.s.Preview(w.as(w.member), r)
	if err != nil || !again.Applicable() || again.Parts[2].Workflow.Name != "Weekly digest: plans (2)" {
		t.Fatalf("the preview of a second time %+v %v", again, err)
	}
	w.apply(w.as(w.member), r)
	for i, name := range []string{"general", "plans", "general (2)", "plans (2)"} {
		got, channel, called := w.flows.created[i], w.channel, "general"
		if i%2 == 1 {
			channel, called = second, "plans"
		}
		def := string(got.Definition)
		if got.Scope != workflows.ScopePerson || got.ChannelID != (uuid.UUID{}) ||
			got.Name != "Weekly digest: "+name || !strings.Contains(def, `"instruction":"`+called+`: `) ||
			!strings.Contains(def, `"reads":"`+channel.String()) || !strings.Contains(def, `"place":"`) {
			t.Errorf("workflow %d: %+v %s", i, got, def)
		}
	}
}

// An encrypted channel takes neither a data set nor a document nor a
// workflow: the preview says that this is why, and nothing is created.
func TestAnEncryptedChannelRefusesATemplatesParts(t *testing.T) {
	w := newWorld(t)
	w.channels.encrypted = map[uuid.UUID]bool{w.channel: true}
	w.sets.refuses, w.docs.refuses = datasets.ErrConflict, documents.ErrConflict
	p, err := w.s.Preview(w.as(w.owner), w.dashboard())
	if err != nil || p.Applicable() {
		t.Fatalf("preview %+v %v", p, err)
	}
	for _, part := range p.Parts {
		if part.DataSet == nil && part.Document == nil {
			continue
		}
		if part.Refusal == nil || part.Refusal.Code != applying.RefusedEncrypted || !strings.Contains(part.Refusal.Message(), "encrypted") {
			t.Errorf("%s: %+v", part.Kind, part.Refusal)
		}
	}
	if _, err := w.s.Apply(w.as(w.owner), w.dashboard()); err == nil || len(w.sets.all)+len(w.docs.all)+len(w.flows.created) != 0 {
		t.Errorf("applied: %v; data sets %v, documents %v, workflows %v", err, w.sets.all, w.docs.all, w.flows.created)
	}
}

// An encrypted channel takes members, so a membership refused there says
// its own reason.
func TestAMembershipRefusedInAnEncryptedChannelSaysWhy(t *testing.T) {
	w := newWorld(t)
	w.channels.encrypted = map[uuid.UUID]bool{w.channel: true}
	delete(w.channels.members[w.channel], w.owner)
	p, err := w.s.Preview(w.as(w.owner), w.standup())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(p.Parts, func(part applying.PartPreview) bool { return part.Kind == definition.KindMembership })
	if i < 0 || p.Parts[i].Refusal == nil || p.Parts[i].Refusal.Code != applying.RefusedNotFound {
		t.Errorf("parts %+v", p.Parts)
	}
}
