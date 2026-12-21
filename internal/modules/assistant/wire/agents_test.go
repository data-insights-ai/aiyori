// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

type listed []assistant.Assistant

func (l listed) Assistants(context.Context) ([]assistant.Assistant, error) { return l, nil }

func (l listed) Assistant(_ context.Context, id uuid.UUID) (assistant.Assistant, error) {
	for _, a := range l {
		if a.ID == id {
			return a, nil
		}
	}
	return assistant.Assistant{}, assistant.ErrNotFound
}

// getAgent asks for one assistant as getAssistant shows it: one the
// caller does not see is none.
func TestTheAgentListGetsOneAssistantByItsID(t *testing.T) {
	ada := uuid.NewV7()
	own := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Helper", OwnerID: &ada}
	got, ok, err := visible{assistants: listed{own}}.VisibleOne(t.Context(), own.ID)
	want := module.HostedAgent{ID: own.ID, DisplayName: "Helper", Owner: ada}
	if err != nil || !ok || got.Settings == nil || got.Settings.DisplayName != "Helper" || bare(got) != want {
		t.Errorf("got %+v, %t, %v", got, ok, err)
	}
	_, ok, err = visible{assistants: listed{own}}.VisibleOne(t.Context(), uuid.NewV7())
	if err != nil || ok {
		t.Errorf("one not seen: %t, %v", ok, err)
	}
}

// The list of every agent gets what listAssistants shows, the
// organization's assistant owned by nobody.
func TestTheAgentListGetsTheAssistantsTheCallerSees(t *testing.T) {
	ada := uuid.NewV7()
	org := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Research", Initials: "RE"}
	own := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Helper", OwnerID: &ada, Disabled: true}
	got, err := visible{assistants: listed{org, own}}.Visible(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if bare(got[0]) != (module.HostedAgent{ID: org.ID, DisplayName: "Research", Initials: "RE"}) ||
		bare(got[1]) != (module.HostedAgent{ID: own.ID, DisplayName: "Helper", Owner: ada, Disabled: true}) {
		t.Errorf("got %+v", got)
	}
}

// bare is h without its settings, which the contract's tests check.
func bare(h module.HostedAgent) module.HostedAgent {
	h.Settings = nil
	return h
}
