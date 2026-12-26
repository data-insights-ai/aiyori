// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// kitTemplate has a part of each kind but a channel.
const kitTemplate = `id: kit
version: 1
texts:
  en: &t
    title: Kit
    summary: One of each.
    parameters: {channel: Channel}
  de: *t
  es: *t
parameters:
  - {name: channel, type: channel, example: Team channel}
parts:
  - {kind: agent, displayName: Kit, instructions: Be kind.}
  - {kind: membership, channelId: "{{params.channel}}"}
  - kind: dataset
    as: figures
    channelId: "{{params.channel}}"
    name: Figures
    columns: [{name: value, type: number}]
  - kind: workflow
    scope: channel
    channelId: "{{params.channel}}"
    name: Greet
    definition:
      trigger: {kind: member}
      steps: [{id: tell, kind: post, text: Hello.}]
  - kind: workflow
    scope: channel
    channelId: "{{params.channel}}"
    name: Part
    definition:
      trigger: {kind: member}
      steps: [{id: tell, kind: post, text: Bye.}]
  - kind: document
    channelId: "{{params.channel}}"
    title: Guide
    markdown: "Read it. [rows](<aiyori:live/data?as=table&dataSetId={{params.figures}}>)"
  - kind: skill
    files:
      - {path: SKILL.md, content: "Greet people."}
`

// kit is the template with replacements, each an old and a new text, as
// its version 2 when there are any.
func kit(replace ...string) fstest.MapFS {
	text := kitTemplate
	for i := 0; i < len(replace); i += 2 {
		if !strings.Contains(text, replace[i]) {
			panic("kit has no " + replace[i])
		}
		text = strings.Replace(text, replace[i], replace[i+1], 1)
	}
	if len(replace) > 0 {
		text = strings.Replace(text, "version: 1", "version: 2", 1)
	}
	return fstest.MapFS{"kit.yaml": {Data: []byte(text)}}
}

// withKit is a world whose owner applied the kit, and then its next
// version came out.
func withKit(t *testing.T, replace ...string) (*world, applying.Applied) {
	t.Helper()
	w := newWorldOf(t, kit())
	a := w.apply(w.as(w.owner), applying.Request{
		TemplateID: "kit", Version: 1, Assistant: newAssistant, Values: map[string]any{"channel": w.channel.String()}, SkillDigests: map[int]string{6: "d1"},
	})
	w.ship(kit(replace...))
	return w, a
}

func (w *world) preview(id uuid.UUID, r applying.UpdateRequest) applying.UpdatePreview {
	w.t.Helper()
	p, err := w.s.PreviewUpdate(w.as(w.owner), id, r)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) update(id uuid.UUID, r applying.UpdateRequest) applying.Applied {
	w.t.Helper()
	if r.Version == 0 {
		r.Version = 2
	}
	a, err := w.s.Update(w.as(w.owner), id, r)
	if err != nil {
		w.t.Fatal(err)
	}
	return a
}

// states are the parts' states by kind, in order.
func states(p applying.UpdatePreview) map[string][]applying.State {
	out := map[string][]applying.State{}
	for _, part := range p.Parts {
		out[part.Kind] = append(out[part.Kind], part.State)
	}
	return out
}

func only(p applying.UpdatePreview, state applying.State) []applying.UpdatePart {
	return slices.DeleteFunc(slices.Clone(p.Parts), func(part applying.UpdatePart) bool { return part.State != state })
}

// Every part the new version writes as before is the same, also with
// another version number, and updating only counts the version up.
func TestAVersionThatChangesNothingWritesNothing(t *testing.T) {
	w, a := withKit(t, "summary: One of each.", "summary: One of every kind.")
	p := w.preview(a.ID, applying.UpdateRequest{})
	if !p.Applicable() || p.Version != 2 || p.Applied.Version != 1 || len(only(p, applying.StateSame)) != 7 {
		t.Fatalf("preview %+v", states(p))
	}
	next := w.update(a.ID, applying.UpdateRequest{})
	if next.Version != 2 || len(next.Parts) != 7 || w.flows.all[a.Parts[3].ID].Version != 1 || w.assistants.all[a.Parts[0].ID].Version != 1 {
		t.Errorf("updated %+v", next)
	}
	again, _ := w.stored(a.ID)
	if again.Version != 2 || !slices.Contains(w.audit.actions(), audit.AssistantTemplateUpdated) || len(w.store.Events()) != 2 {
		t.Errorf("stored version %d, audit %v, events %v", again.Version, w.audit.actions(), w.store.Events())
	}
}

// changes are the kit's new texts, by kind, with a workflow more and one
// less.
var changes = []string{
	"displayName: Kit, instructions: Be kind.", "displayName: Kit two, instructions: Be kinder.",
	"{name: value, type: number}", "{name: value, type: number}, {name: note, type: text}",
	"text: Hello.", "text: Good morning.",
	"name: Part", "name: Review",
	"title: Guide", "title: Handbook",
	"Greet people.", "Greet everybody.",
}

// What the template changed and nobody else is written anew: the preview
// shows the text now and after, and what was created stays the same thing.
func TestAChangedPartIsWrittenAnew(t *testing.T) {
	w, a := withKit(t, changes...)
	w.assistants.skills.digest = "d2"
	p := w.preview(a.ID, applying.UpdateRequest{})
	if len(only(p, applying.StateChanged)) != 6 || !p.Applicable() {
		t.Fatalf("preview %+v", states(p))
	}
	for _, part := range only(p, applying.StateChanged) {
		if !part.Writes || part.Now == nil || part.ID == (uuid.UUID{}) {
			t.Errorf("%s: %+v", part.Kind, part)
		}
	}
	if agent := p.Parts[0]; agent.Now.Instructions != "Be kind." || agent.Assistant.Instructions != "Be kinder." {
		t.Errorf("the assistant now %+v, after %+v", agent.Now, agent.Assistant)
	}
	next := w.update(a.ID, applying.UpdateRequest{SkillDigests: map[int]string{6: "d2"}})
	for i, part := range next.Parts {
		if part.ID != a.Parts[i].ID {
			t.Errorf("%s is %s, was %s", part.Kind, part.ID, a.Parts[i].ID)
		}
	}
	if got := w.assistants.all[partOf(a, "agent").ID]; got.DisplayName != "Kit two" || got.Instructions != "Be kinder." {
		t.Errorf("the assistant %+v", got)
	}
	if got := w.sets.all[partOf(a, "dataset").ID]; len(got.Columns) != 2 {
		t.Errorf("the data set %+v", got)
	}
	greet, review := w.flows.all[a.Parts[3].ID], w.flows.all[a.Parts[4].ID]
	if greet.Version != 2 || !strings.Contains(string(greet.Definition), "Good morning.") || review.Name != "Review" {
		t.Errorf("the workflows %+v %+v", greet, review)
	}
	if got := w.docs.all[partOf(a, "document").ID]; got.Title != "Handbook" {
		t.Errorf("the document %+v", got)
	}
	if got := w.assistants.skills.files[partOf(a, "skill").ID]; string(got["SKILL.md"]) != "Greet everybody." {
		t.Errorf("the skill %q", got)
	}
	if again := w.preview(a.ID, applying.UpdateRequest{}); len(only(again, applying.StateSame)) != 7 {
		t.Errorf("afterwards %+v", states(again))
	}
}

// A part someone changed since stays, unless overwrite names it.
func TestAnEditedPartStaysUnlessNamed(t *testing.T) {
	w, a := withKit(t, changes...)
	bot, flow, doc := partOf(a, "agent").ID, a.Parts[3].ID, partOf(a, "document").ID
	edited := w.assistants.all[bot]
	edited.Instructions = "Ours."
	w.assistants.all[bot] = edited
	mine := w.flows.all[flow]
	mine.Name = "Our greeting"
	w.flows.all[flow] = mine
	w.flows.held[w.channel] = []string{"Our greeting", "Part"}
	w.docs.touched = []uuid.UUID{doc}
	p := w.preview(a.ID, applying.UpdateRequest{Overwrite: []uuid.UUID{flow}})
	got := only(p, applying.StateEdited)
	if len(got) != 3 || got[0].Now.Instructions != "Ours." || got[0].Writes || !got[1].Writes || got[1].Now.Name != "Our greeting" || got[2].Writes {
		t.Fatalf("edited %+v", got)
	}
	digests := map[int]string{6: "d1"}
	w.update(a.ID, applying.UpdateRequest{Overwrite: []uuid.UUID{flow}, SkillDigests: digests})
	if w.assistants.all[bot].Instructions != "Ours." || w.flows.all[flow].Name != "Greet" || w.docs.all[doc].Title != "Guide" {
		t.Errorf("the assistant %+v, the workflow %+v, the document %+v", w.assistants.all[bot], w.flows.all[flow], w.docs.all[doc])
	}
	left := w.preview(a.ID, applying.UpdateRequest{})
	if len(only(left, applying.StateEdited)) != 2 {
		t.Errorf("afterwards %+v", states(left))
	}
	w.docs.touched = nil // as its owner answers once it was written anew
	w.update(a.ID, applying.UpdateRequest{Overwrite: []uuid.UUID{bot}})
	if w.assistants.all[bot].Instructions != "Be kinder." || w.docs.all[doc].Title != "Handbook" {
		t.Errorf("the assistant %+v, the document %+v", w.assistants.all[bot], w.docs.all[doc])
	}
}

// secondWorkflow is what the kit's first workflow part follows once a new
// one stands before it.
const secondWorkflow = `  - kind: workflow
    scope: channel
    channelId: "{{params.channel}}"
    name: Report
    definition:
      trigger: {kind: member}
      steps: [{id: tell, kind: post, text: Report.}]
`

// A part the new version has more is created, and one it has less removed;
// parts are known by their name, not by their place.
func TestAPartMoreIsCreatedAndOneLessRemoved(t *testing.T) {
	gone := kitTemplate[strings.LastIndex(kitTemplate, "  - kind: workflow"):strings.Index(kitTemplate, "  - kind: document")]
	w, a := withKit(t, gone, "", "  - kind: dataset", secondWorkflow+"  - kind: dataset")
	// Report is the second of the kind left: it takes the place of Part.
	p := w.preview(a.ID, applying.UpdateRequest{})
	if len(only(p, applying.StateAdded)) != 0 || len(only(p, applying.StateChanged)) != 1 {
		t.Fatalf("one for one %+v", states(p))
	}
	w.ship(kit("  - kind: dataset", secondWorkflow+"  - kind: dataset"))
	p = w.preview(a.ID, applying.UpdateRequest{})
	if added := only(p, applying.StateAdded); len(added) != 1 || added[0].Workflow.Name != "Report" || !added[0].Writes || added[0].ID != (uuid.UUID{}) {
		t.Fatalf("added %+v", states(p))
	}
	next := w.update(a.ID, applying.UpdateRequest{})
	if len(next.Parts) != 8 || w.flows.count() != 3 {
		t.Fatalf("parts %+v", next.Parts)
	}
	w.ship(kit(gone, ""))
	p = w.preview(a.ID, applying.UpdateRequest{})
	removed := only(p, applying.StateRemoved)
	if len(removed) != 2 || !removed[0].Writes {
		t.Fatalf("removed %+v", states(p))
	}
	next = w.update(a.ID, applying.UpdateRequest{})
	if len(next.Parts) != 6 || len(w.flows.deleted) != 2 || slices.Contains(w.flows.deleted, a.Parts[3].ID) {
		t.Errorf("parts %+v, deleted %v", next.Parts, w.flows.deleted)
	}
}

// What someone removed stays away, unless restore names it: it is created
// again, and a document that shows it shows the new one.
func TestAGonePartStaysAwayUnlessRestored(t *testing.T) {
	w, a := withKit(t, "summary: One of each.", "summary: More.")
	set, bot := partOf(a, "dataset").ID, partOf(a, "agent").ID
	delete(w.sets.all, set)
	delete(w.channels.members[w.channel], bot)
	p := w.preview(a.ID, applying.UpdateRequest{})
	if gone := only(p, applying.StateGone); len(gone) != 2 || gone[0].Writes || gone[1].Writes || !p.Applicable() {
		t.Fatalf("gone %+v", states(p))
	}
	next := w.update(a.ID, applying.UpdateRequest{})
	if len(w.sets.all) != 0 || len(next.Parts) != 7 {
		t.Fatalf("data sets %v, parts %+v", w.sets.all, next.Parts)
	}
	next = w.update(a.ID, applying.UpdateRequest{Restore: []uuid.UUID{set, w.channel}})
	made := partOf(next, "dataset").ID
	if _, there := w.sets.all[made]; !there || made == set {
		t.Errorf("the data set %s, was %s", made, set)
	}
	if _, in := w.channels.role(w.channel, bot); !in {
		t.Error("the assistant is not in the channel again")
	}
	if text := w.docs.all[partOf(a, "document").ID].Markdown; !strings.Contains(text, made.String()) {
		t.Errorf("the document %q", text)
	}
}

// A data set loses no column and no type, whoever added it.
func TestADataSetKeepsItsColumns(t *testing.T) {
	w, a := withKit(t, "{name: value, type: number}", "{name: other, type: text}")
	set := partOf(a, "dataset").ID
	w.update(a.ID, applying.UpdateRequest{})
	want := []datasets.Column{{Name: "value", Type: "number"}, {Name: "other", Type: "text"}}
	if got := w.sets.all[set].Columns; !slices.Equal(got, want) {
		t.Errorf("columns %+v", got)
	}
}

// An assistant the applier chose keeps its name and instructions, and text
// in the channel's document is written once.
func TestWhatIsNotTheTemplatesIsNeverWritten(t *testing.T) {
	w := newWorldOf(t, fstest.MapFS{"welcome.yaml": {Data: []byte(purposeTemplate)}})
	w.docs.channel = uuid.NewV7()
	bot, err := w.assistants.Create(w.as(w.owner), newAssistantOf("Mine"))
	if err != nil {
		t.Fatal(err)
	}
	a := w.apply(w.as(w.owner), applying.Request{
		TemplateID: "welcome", Version: 1, Assistant: applying.Choice{ID: bot.ID}, Values: map[string]any{"channel": w.channel.String()},
	})
	next := strings.NewReplacer("version: 1", "version: 2", "Buddy", "Pal", "What this channel is for.", "Another purpose.").Replace(purposeTemplate)
	w.ship(fstest.MapFS{"welcome.yaml": {Data: []byte(next)}})
	if p := w.preview(a.ID, applying.UpdateRequest{}); len(only(p, applying.StateSame)) != 2 {
		t.Fatalf("preview %+v", states(p))
	}
	w.update(a.ID, applying.UpdateRequest{})
	if w.assistants.all[bot.ID].DisplayName != "Mine" || w.docs.section != "What this channel is for." {
		t.Errorf("the assistant %+v, the section %q", w.assistants.all[bot.ID], w.docs.section)
	}
}

// Who may not write a part is refused in the preview, and nothing is
// written; what is the same needs no right.
func TestARefusedPartRefusesTheWholeUpdate(t *testing.T) {
	w, a := withKit(t, changes...)
	w.channels.members[w.channel][w.owner] = chat.RoleMember
	flow := w.flows.all[a.Parts[3].ID]
	flow.Manageable = false
	w.flows.all[flow.ID] = flow
	p := w.preview(a.ID, applying.UpdateRequest{})
	if p.Applicable() || p.Parts[0].Refusal != nil {
		t.Fatalf("preview %+v", p)
	}
	_, err := w.s.Update(w.as(w.owner), a.ID, applying.UpdateRequest{Version: 2, SkillDigests: map[int]string{6: "d1"}})
	part, _ := errors.AsType[*templates.PartError](err)
	if part == nil || !part.Updating || part.Kind != "workflow" || !errors.Is(err, workflows.ErrForbidden) ||
		!strings.Contains(part.Error(), "nothing was changed") {
		t.Errorf("updated: %v", err)
	}
	if w.assistants.all[a.Parts[0].ID].Version != 1 {
		t.Error("the assistant was written")
	}
}
