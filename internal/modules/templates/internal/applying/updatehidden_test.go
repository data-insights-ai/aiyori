// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

const ownWorkflow = `  - kind: workflow
    scope: person
    name: Mine
    definition:
      trigger: {kind: schedule, times: ["09:00"], weekdays: [mon], timeZone: Europe/Vienna}
      steps: [{id: tell, kind: agent, agentId: {example: Kit}, place: "{{params.direct}}", thread: none, instruction: Mine.}]
`

// Another person's own workflow is hidden, not gone: an update leaves it
// as it is, one that drops it keeps it in the row for them, and removing
// the applied template is refused while it is there.
func TestAnothersOwnWorkflowIsHiddenAndKept(t *testing.T) {
	with := []string{"kind: agent, displayName", "kind: agent, as: direct, displayName", "  - kind: document", ownWorkflow + "  - kind: document"}
	first := kit(with...)
	first["kit.yaml"].Data = []byte(strings.Replace(string(first["kit.yaml"].Data), "version: 2", "version: 1", 1))
	w := newWorldOf(t, first)
	a := w.apply(w.as(w.owner), applying.Request{
		TemplateID: "kit", Version: 1, Assistant: newAssistant, Values: map[string]any{"channel": w.channel.String()}, SkillDigests: map[int]string{7: "d1"},
	})
	at := slices.IndexFunc(a.Parts, func(p applying.AppliedPart) bool { return w.flows.all[p.ID].Name == "Mine" })
	mine := a.Parts[at].ID
	w.flows.person(mine, func(f *workflows.Workflow) { f.OwnerID = w.member })

	w.ship(kit(append(with, "instruction: Mine.", "instruction: Mine too.")...))
	r := applying.UpdateRequest{Restore: []uuid.UUID{mine}}
	hidden := only(w.preview(a.ID, r), applying.StateHidden)
	if len(hidden) != 1 || hidden[0].ID != mine || hidden[0].Writes || hidden[0].Refusal != nil {
		t.Fatalf("preview %+v", states(w.preview(a.ID, r)))
	}
	w.update(a.ID, applying.UpdateRequest{})

	w.ship(kit())
	if hidden := only(w.preview(a.ID, applying.UpdateRequest{}), applying.StateHidden); len(hidden) != 1 || hidden[0].Writes {
		t.Errorf("dropped: %+v", hidden)
	}
	for range 2 { // updating again keeps it as well
		next := w.update(a.ID, applying.UpdateRequest{Version: 1})
		if last := next.Parts[len(next.Parts)-1]; last.ID != mine || !last.Obsolete || len(w.flows.deleted) != 0 {
			t.Fatalf("parts %+v, deleted %v", next.Parts, w.flows.deleted)
		}
	}
	if _, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{}); !errors.Is(err, workflows.ErrForbidden) || w.store.Len() != 1 {
		t.Errorf("removed: %v, %d stored", err, w.store.Len())
	}
	w.flows.person(mine, func(f *workflows.Workflow) { f.OwnerID = w.owner })
	next := w.update(a.ID, applying.UpdateRequest{Version: 1})
	if len(next.Parts) != 7 || !slices.Contains(w.flows.deleted, mine) {
		t.Errorf("by who sees it: parts %+v, deleted %v", next.Parts, w.flows.deleted)
	}
}

// A preview opens no direct conversation, also of a row of 0.6.0, which
// does not say which one it has.
func TestAPreviewOpensNoDirectConversation(t *testing.T) {
	w := newWorld(t)
	a := w.apply(w.as(w.owner), applying.Request{TemplateID: "weekly-digest", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channels": []any{w.channel.String()}, "days": []any{"fri"}, "time": "15:00", "timeZone": "Europe/Vienna",
	}})
	old := a
	old.Parts = slices.Clone(a.Parts)
	for i := range old.Parts {
		old.Parts[i].Key, old.Parts[i].Direct = "", uuid.UUID{}
	}
	if err := w.store.Replace(t.Context(), a, old, templates.AppliedEvent{AppliedID: a.ID}); err != nil {
		t.Fatal(err)
	}
	if p := w.preview(a.ID, applying.UpdateRequest{}); len(only(p, applying.StateSame)) != len(a.Parts) {
		t.Errorf("found again: %+v", states(p))
	}
	w.channels.directs = nil // as if it was never opened
	w.preview(a.ID, applying.UpdateRequest{})
	if len(w.channels.directs) != 0 {
		t.Errorf("opened %v", w.channels.directs)
	}
}

// Ids are kept in one spelling, whatever the caller's.
func TestIDsAreStoredInOneSpelling(t *testing.T) {
	w := newWorldOf(t, kit())
	loud := strings.ToUpper(w.channel.String())
	a := w.apply(w.as(w.owner), applying.Request{
		TemplateID: "kit", Version: 1, Assistant: newAssistant, Values: map[string]any{"channel": loud}, SkillDigests: map[int]string{6: "d1"},
	})
	stored, _ := w.stored(a.ID)
	if stored.Values["channel"] != w.channel.String() {
		t.Errorf("applied with %v", stored.Values)
	}
	old := stored
	old.Values = map[string]any{"channel": loud} // as a release before kept it
	if err := w.store.Replace(t.Context(), stored, old, templates.AppliedEvent{AppliedID: a.ID}); err != nil {
		t.Fatal(err)
	}
	w.update(a.ID, applying.UpdateRequest{Version: 1})
	if stored, _ = w.stored(a.ID); stored.Values["channel"] != w.channel.String() {
		t.Errorf("updated with %v", stored.Values)
	}
}
