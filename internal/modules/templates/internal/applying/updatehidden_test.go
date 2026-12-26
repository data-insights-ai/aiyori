// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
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
	if _, err := w.s.Remove(w.as(w.owner), a.ID, applying.Removal{}); !errors.Is(err, workflows.ErrForbidden) || w.store.Len() != 1 ||
		!strings.Contains(err.Error(), "nothing was removed") {
		t.Errorf("removed: %v, %d stored", err, w.store.Len())
	}
	if len(w.assistants.skills.files) != 1 || len(w.docs.all) != 1 || len(w.sets.all) != 1 || len(w.flows.deleted) != 0 {
		t.Errorf("a refused removal removed parts: deleted %v", w.flows.deleted)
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

// Another admin who updates the organization's template gets their own
// direct conversation, not that of who applied it, which the row keeps.
func TestAnotherAdminUpdatesWithTheirOwnDirectConversation(t *testing.T) {
	as := []string{"kind: agent, displayName", "kind: agent, as: direct, displayName"}
	first := kit(as...)
	first["kit.yaml"].Data = []byte(strings.Replace(string(first["kit.yaml"].Data), "version: 2", "version: 1", 1))
	w := newWorldOf(t, first)
	second := uuid.NewV7()
	w.channels.members[w.channel][w.admin], w.channels.members[w.channel][second] = chat.RoleOwner, chat.RoleOwner
	organizations := newAssistant
	organizations.Owner = assistant.OwnerOrganization
	a := w.apply(w.as(w.admin), applying.Request{
		TemplateID: "kit", Version: 1, Assistant: organizations, Values: map[string]any{"channel": w.channel.String()}, SkillDigests: map[int]string{6: "d1"},
	})
	appliers := a.Parts[0].Direct
	w.ship(kit(append(as, "  - kind: document", ownWorkflow+"  - kind: document")...))
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: second, Role: identity.RoleAdmin})
	next, err := w.s.Update(ctx, a.ID, applying.UpdateRequest{Version: 2})
	if err != nil {
		t.Fatal(err)
	}
	made := w.flows.created[len(w.flows.created)-1]
	text := string(made.Definition)
	if made.Name != "Mine" || strings.Contains(text, appliers.String()) || !strings.Contains(text, w.channels.direct.String()) {
		t.Errorf("created %s: %s, the applier's is %s", made.Name, text, appliers)
	}
	if _, reads := w.channels.role(w.channels.direct, second); !reads || next.Parts[0].Direct != appliers {
		t.Errorf("reads theirs: %v; the row keeps %s, was %s", reads, next.Parts[0].Direct, appliers)
	}
}
