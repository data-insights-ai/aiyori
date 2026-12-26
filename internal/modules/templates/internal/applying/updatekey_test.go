// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// A key without chat:write neither finds nor opens the direct
// conversation with the assistant: the preview refuses the assistant that
// would open it and the workflow that names it, shows nothing of either's
// place, and compares the other parts.
func TestAKeyThatOpensNoDirectConversationIsRefusedTheParts(t *testing.T) {
	naming := []string{"kind: agent, displayName", "kind: agent, as: direct, displayName", "  - kind: document", ownWorkflow + "  - kind: document"}
	first := kit(naming...)
	first["kit.yaml"].Data = []byte(strings.Replace(string(first["kit.yaml"].Data), "version: 2", "version: 1", 1))
	scopes := []string{
		identity.ScopeTemplateWrite, identity.ScopeAssistantRead, identity.ScopeAssistantWrite, identity.ScopeWorkflowWrite,
		identity.ScopeSkillWrite, identity.ScopeDatasetsWrite, identity.ScopeDocumentsWrite, identity.ScopeChatRead,
	}
	for name, was := range map[string]struct {
		applied fstest.MapFS
		mine    applying.State
	}{
		"which the applied workflow names": {first, applying.StateGone},
		"which a new workflow names":       {kit(), applying.StateAdded},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorldOf(t, was.applied)
			a := w.apply(w.as(w.owner), applying.Request{
				TemplateID: "kit", Version: 1, Assistant: newAssistant, Values: map[string]any{"channel": w.channel.String()},
				SkillDigests: map[int]string{6: "d1", 7: "d1"},
			})
			// As a row of 0.6.0, which does not say which conversation it is.
			old := a
			old.Parts = slices.Clone(a.Parts)
			for i := range old.Parts {
				old.Parts[i].Key, old.Parts[i].Direct = "", uuid.UUID{}
			}
			if err := w.store.Replace(t.Context(), a, old, templates.AppliedEvent{AppliedID: a.ID}); err != nil {
				t.Fatal(err)
			}
			w.ship(kit(naming...))
			opened := len(w.channels.directs)

			key := w.withKey(w.owner, scopes...)
			p, err := w.s.PreviewUpdate(key, a.ID, applying.UpdateRequest{})
			if err != nil {
				t.Fatalf("no preview: %v", err)
			}
			for _, part := range p.Parts {
				w.checkRefused(part, was.mine)
			}
			if p.Applicable() {
				t.Error("applicable")
			}
			_, err = w.s.Update(key, a.ID, applying.UpdateRequest{Version: 2, SkillDigests: map[int]string{6: "d1", 7: "d1"}})
			if !errors.Is(err, identity.ErrForbidden) || w.assistants.all[a.Parts[0].ID].Version != 1 || len(w.channels.directs) != opened {
				t.Errorf("updated: %v", err)
			}
		})
	}
}

// checkRefused checks a part of that preview: only the assistant, its
// membership and the person's own workflow, in state mine, are refused,
// and none shows the conversation.
func (w *world) checkRefused(part applying.UpdatePart, mine applying.State) {
	w.t.Helper()
	own := part.Kind == definition.KindWorkflow && part.ChannelID == uuid.UUID{}
	refused := own || part.Kind == definition.KindAgent || part.Kind == definition.KindMembership
	if refused != (part.Refusal != nil) || refused && part.Refusal.Code != applying.RefusedForbidden {
		w.t.Errorf("%s in %s: refusal %+v", part.Kind, part.ChannelID, part.Refusal)
	}
	if own && (part.State != mine || part.Now != nil) {
		w.t.Errorf("the workflow %+v", part)
	}
	if part.Workflow != nil && len(w.channels.directs) > 0 && strings.Contains(string(part.Workflow.Definition), w.channels.direct.String()) {
		w.t.Errorf("shows the conversation: %s", part.Workflow.Definition)
	}
}

// Applying opens the conversation too, so its preview refuses the
// assistant to a key that may not.
func TestAKeyThatOpensNoDirectConversationIsRefusedTheAssistant(t *testing.T) {
	w := newWorld(t)
	key := w.withKey(w.owner, identity.ScopeTemplateWrite, identity.ScopeAssistantWrite, identity.ScopeWorkflowWrite, identity.ScopeChatRead)
	p, err := w.s.Preview(key, applying.Request{TemplateID: "weekly-digest", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channels": []any{w.channel.String()}, "days": []any{"fri"}, "time": "15:00", "timeZone": "Europe/Vienna",
	}})
	if err != nil || p.Applicable() || p.Parts[0].Refusal == nil || p.Parts[0].Refusal.Code != applying.RefusedForbidden {
		t.Errorf("preview %+v %v", p, err)
	}
}
