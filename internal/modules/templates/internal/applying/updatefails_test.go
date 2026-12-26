// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
)

func newAssistantOf(name string) assistant.NewAssistant {
	return assistant.NewAssistant{Owner: assistant.OwnerMe, DisplayName: name, Provider: "anthropic", Model: "claude-sonnet-5-5"}
}

// projectWith is the project channel's template with
// replacements.
func projectWith(t *testing.T, replace ...string) fs.FS {
	t.Helper()
	raw, err := fs.ReadFile(templatestest.Project, "project-channel.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return fstest.MapFS{"project-channel.yaml": {Data: []byte(strings.NewReplacer(replace...).Replace(string(raw)))}}
}

// A part that fails takes back those written before it.
func TestAFailedUpdateIsTakenBack(t *testing.T) {
	w, a := withKit(t, changes...)
	w.flows.failsUpdate = errBroken
	_, err := w.s.Update(w.as(w.owner), a.ID, applying.UpdateRequest{Version: 2, SkillDigests: map[int]string{6: "d1"}})
	part, _ := errors.AsType[*templates.PartError](err)
	if part == nil || !part.Created || len(part.UndoFailed) != 0 || !errors.Is(err, errBroken) || !strings.Contains(part.Error(), "were undone") {
		t.Fatalf("updated: %v", err)
	}
	if got := w.assistants.all[a.Parts[0].ID]; got.DisplayName != "Kit" || got.Instructions != "Be kind." {
		t.Errorf("the assistant %+v", got)
	}
	if stored, _ := w.stored(a.ID); stored.Version != 1 {
		t.Errorf("stored version %d", stored.Version)
	}
	w.flows.failsUpdate = nil
	w.store.Fails = errBroken
	_, err = w.s.Update(w.as(w.owner), a.ID, applying.UpdateRequest{Version: 2, SkillDigests: map[int]string{6: "d1"}})
	flow, doc := w.flows.all[a.Parts[3].ID], w.docs.all[partOf(a, "document").ID]
	skill := string(w.assistants.skills.files[partOf(a, "skill").ID]["SKILL.md"])
	if !errors.Is(err, errBroken) || !strings.Contains(string(flow.Definition), "Hello.") || doc.Title != "Guide" || skill != "Greet people." {
		t.Errorf("%v; the workflow %s, the document %q, the skill %q", err, flow.Definition, doc.Title, skill)
	}
}

// Undoing writes a workflow's old definition as the caller, who becomes
// its owner: one another person let run comes back turned off, and the
// answer says so, whether a part or the store failed. The caller's own
// runs again.
func TestAnotherPersonsWorkflowComesBackTurnedOff(t *testing.T) {
	r := applying.UpdateRequest{Version: 2, SkillDigests: map[int]string{6: "d1"}}
	for name, c := range map[string]struct {
		fail func(*world)
		want error
	}{
		"a part":    {func(w *world) { w.docs.failsRewrite = errBroken }, errBroken},
		"the store": {func(w *world) { w.store.Fails = templates.ErrStale }, templates.ErrStale},
	} {
		w, a := withKit(t, changes...)
		theirs, own := a.Parts[3].ID, a.Parts[4].ID
		flow := w.flows.all[theirs]
		flow.OwnerID = w.member
		w.flows.all[theirs] = flow
		c.fail(w)
		_, err := w.s.Update(w.as(w.owner), a.ID, r)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), "parts [3] belonged to someone else") {
			t.Errorf("%s: %v", name, err)
		}
		if got := w.flows.all[theirs]; got.Enabled || !strings.Contains(string(got.Definition), "Hello.") {
			t.Errorf("%s: another's enabled %v, %s", name, got.Enabled, got.Definition)
		}
		if got := w.flows.all[own]; !got.Enabled || got.Name != "Part" {
			t.Errorf("%s: the caller's own %+v", name, got)
		}
	}
}

// A removal that fails leaves the part with the updated template, and
// updating again removes it.
func TestAFailedRemovalIsTakenUpAgain(t *testing.T) {
	dropped := kitTemplate[strings.LastIndex(kitTemplate, "  - kind: workflow"):strings.Index(kitTemplate, "  - kind: document")]
	w, a := withKit(t, dropped, "")
	w.flows.failsDelete = errBroken
	_, err := w.s.Update(w.as(w.owner), a.ID, applying.UpdateRequest{Version: 2})
	part, _ := errors.AsType[*templates.PartError](err)
	if part == nil || !part.Removing || !part.Updating || !strings.Contains(part.Error(), "was updated") {
		t.Fatalf("updated: %v", err)
	}
	stored, _ := w.stored(a.ID)
	if stored.Version != 2 || len(stored.Parts) != 7 || !stored.Parts[6].Obsolete {
		t.Fatalf("stored %+v", stored)
	}
	w.flows.failsDelete = nil
	if p := w.preview(a.ID, applying.UpdateRequest{}); len(only(p, applying.StateRemoved)) != 1 {
		t.Errorf("preview %+v", states(p))
	}
	next := w.update(a.ID, applying.UpdateRequest{})
	if len(next.Parts) != 6 || len(w.flows.deleted) != 1 || w.flows.deleted[0] != a.Parts[4].ID {
		t.Errorf("parts %+v, deleted %v", next.Parts, w.flows.deleted)
	}
}

// An update that is not the one the preview showed is refused.
func TestAStaleUpdateIsRefused(t *testing.T) {
	w, a := withKit(t, changes...)
	digests := map[int]string{6: "d1"}
	for name, c := range map[string]struct {
		r    applying.UpdateRequest
		want error
	}{
		"no version":              {applying.UpdateRequest{SkillDigests: digests}, templates.ErrInvalidInput},
		"another version":         {applying.UpdateRequest{Version: 1, SkillDigests: digests}, templates.ErrStale},
		"another skill":           {applying.UpdateRequest{Version: 2, SkillDigests: map[int]string{6: "d0"}}, templates.ErrStale},
		"overwriting an unedited": {applying.UpdateRequest{Version: 2, SkillDigests: digests, Overwrite: []uuid.UUID{a.Parts[0].ID}}, templates.ErrStale},
		"restoring one there":     {applying.UpdateRequest{Version: 2, SkillDigests: digests, Restore: []uuid.UUID{a.Parts[2].ID}}, templates.ErrStale},
		"a value it has": {applying.UpdateRequest{
			Version: 2, SkillDigests: digests, Values: map[string]any{"channel": uuid.NewV7().String()},
		}, templates.ErrInvalidInput},
	} {
		_, err := w.s.Update(w.as(w.owner), a.ID, c.r)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.s.PreviewUpdate(w.as(w.member), a.ID, applying.UpdateRequest{}); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("another's: %v", err)
	}
	if got := w.assistants.all[a.Parts[0].ID]; got.Version != 1 {
		t.Errorf("the assistant %+v", got)
	}
}

// A parameter the new version adds asks for its value; the others keep
// theirs.
func TestANewParameterAsksForItsValue(t *testing.T) {
	w, a := withKit(t,
		"parameters: {channel: Channel}", "parameters: {channel: Channel, tone: Tone}",
		"  - {name: channel, type: channel, example: Team channel}\n",
		"  - {name: channel, type: channel, example: Team channel}\n  - {name: tone, type: text, maxLength: 20, example: calm}\n",
		"Be kind.", "\"Be {{params.tone}}.\"")
	p := w.preview(a.ID, applying.UpdateRequest{})
	if p.Applicable() || len(p.Problems) != 1 || p.Problems[0].Path != "/values/tone" || len(p.Parts) != 0 {
		t.Fatalf("preview %+v", p)
	}
	_, err := w.s.Update(w.as(w.owner), a.ID, applying.UpdateRequest{Version: 2})
	if invalid, _ := errors.AsType[*templates.Invalid](err); invalid == nil {
		t.Errorf("without a value: %v", err)
	}
	next := w.update(a.ID, applying.UpdateRequest{Values: map[string]any{"tone": "brief"}})
	stored, _ := w.stored(a.ID)
	if next.Values["tone"] != "brief" || stored.Values["tone"] != "brief" || stored.Values["channel"] != w.channel.String() {
		t.Errorf("values %v, stored %v", next.Values, stored.Values)
	}
	if got := w.assistants.all[a.Parts[0].ID].Instructions; got != "Be brief." {
		t.Errorf("instructions %q", got)
	}
}

// A row of 0.6.0 has the hash of a part's fields and no key: its parts are
// told changed from edited all the same.
func TestARowOfTheReleaseBeforeIsUpdated(t *testing.T) {
	w, a := withKit(t, changes...)
	first := newWorldOf(t, kit())
	def, _, err := first.templates.Definition(first.as(first.owner), "kit")
	if err != nil {
		t.Fatal(err)
	}
	catalog := first.templates.Catalog()
	values := map[string]any{"channel": w.channel.String()}
	known := definition.Known{Created: map[string]uuid.UUID{"figures": partOf(a, "dataset").ID}, Channels: map[uuid.UUID]string{w.channel: "general"}}
	parts, problems := definition.RenderIn(def, values, known, catalog)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	old := a
	old.Parts = append([]applying.AppliedPart(nil), a.Parts...)
	for i := range old.Parts {
		old.Parts[i].Key, old.Parts[i].Hash = "", hashOfFields(t, definition.WithAssistant(parts[old.Parts[i].Index], a.Parts[0].ID.String(), catalog))
	}
	if err := w.store.Replace(t.Context(), a, old, templates.AppliedEvent{AppliedID: a.ID}); err != nil {
		t.Fatal(err)
	}
	flow := w.flows.all[a.Parts[4].ID]
	flow.Name = "Ours"
	w.flows.all[flow.ID] = flow
	p := w.preview(a.ID, applying.UpdateRequest{})
	if len(only(p, applying.StateChanged)) != 5 || len(only(p, applying.StateEdited)) != 1 || only(p, applying.StateEdited)[0].ID != flow.ID {
		t.Fatalf("preview %+v", states(p))
	}
	next := w.update(a.ID, applying.UpdateRequest{SkillDigests: map[int]string{6: "d1"}})
	if next.Parts[4].Key == "" || next.Parts[4].Hash != old.Parts[4].Hash {
		t.Errorf("the edited part %+v", next.Parts[4])
	}
}

func hashOfFields(t *testing.T, fields map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(fields, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Each shipped template applied through the workflows' and the data sets'
// own services is the same right after: neither reads back otherwise than
// it was written.
func TestWhatWasJustAppliedIsTheSame(t *testing.T) {
	w := newEngineWorld(t)
	w.standup(newAssistant)
	w.apply(applying.Request{TemplateID: "dashboard", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channel": w.channel.String(), "title": "Shop", "figure": "Orders", "about": "Orders of each day.",
	}})
	w.apply(applying.Request{TemplateID: "weekly-digest", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channels": []any{w.channel.String()}, "days": []any{"fri"}, "time": "15:00", "timeZone": "Europe/Vienna",
	}})
	list, _, err := w.s.List(w.asOwner(), nil, 0)
	if err != nil || len(list) != 3 {
		t.Fatalf("applied %d, %v", len(list), err)
	}
	for _, a := range list {
		p, err := w.s.PreviewUpdate(w.asOwner(), a.ID, applying.UpdateRequest{})
		if err != nil || !p.Applicable() || len(only(p, applying.StateSame)) != len(a.Parts) {
			t.Errorf("%s: %+v %+v %v", a.TemplateID, states(p), p.Problems, err)
		}
	}
}
