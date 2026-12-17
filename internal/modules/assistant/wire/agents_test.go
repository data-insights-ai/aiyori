// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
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
// caller does not see is the invocations module's not found.
func TestTheAgentListGetsOneAssistantByItsID(t *testing.T) {
	ada := uuid.NewV7()
	own := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Helper", OwnerID: &ada}
	got, err := visible{listed{own}}.VisibleOne(t.Context(), own.ID)
	if err != nil || got != (invocations.Hosted{ID: own.ID, DisplayName: "Helper", Owner: ada}) {
		t.Errorf("got %+v, %v", got, err)
	}
	_, err = visible{listed{own}}.VisibleOne(t.Context(), uuid.NewV7())
	if !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("one not seen: %v", err)
	}
}

// The list of every agent gets what listAssistants shows, the
// organization's assistant owned by nobody.
func TestTheAgentListGetsTheAssistantsTheCallerSees(t *testing.T) {
	ada := uuid.NewV7()
	org := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Research", Initials: "RE"}
	own := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Helper", OwnerID: &ada, Disabled: true}
	got, err := visible{listed{org, own}}.Visible(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got[0] != (invocations.Hosted{ID: org.ID, DisplayName: "Research", Initials: "RE", Owner: invocations.Nobody}) ||
		got[1] != (invocations.Hosted{ID: own.ID, DisplayName: "Helper", Owner: ada, Disabled: true}) {
		t.Errorf("got %+v", got)
	}
}
