// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi/moduletools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Grants are the ports that keep what a run's module tools may do.
type Grants interface {
	jobs.Granter
	moduletools.Grants
}

// grantsCases are what the grants' store holds of the runs' tool grants.
var grantsCases = cases{
	{"a run's grant is kept once and read back", keptGrants},
	{"a grant is extended", extendedGrants},
}

// grant is what ada's mention of bot in a channel may do until minute.
func grant(minute int) runs.ToolGrant {
	return runs.ToolGrant{RequestedBy: uuid.NewV7(), AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7(), Place: runs.PlaceMentions,
		MessageID: uuid.NewV7(), KeyID: uuid.NewV7(), ExpiresAt: at(minute)}
}

func keptGrants(t *testing.T, s Stores) {
	ctx, runID := t.Context(), uuid.NewV7()
	in := grant(30)
	in.WorkflowID, in.RunDepth = uuid.NewV7(), 3
	if err := s.Grants.PutToolGrantTx(ctx, runID, in, at(1)); err != nil {
		t.Fatal(err)
	}
	other := grant(40)
	if err := s.Grants.PutToolGrantTx(ctx, runID, other, at(2)); err != nil {
		t.Fatal(err)
	}
	got := must(s.Grants.ToolGrant(ctx, runID))(t)
	got.ExpiresAt = got.ExpiresAt.UTC()
	if got.RequestedBy != in.RequestedBy || got.AssistantID != in.AssistantID || got.ChannelID != in.ChannelID || got.Place != runs.PlaceMentions ||
		got.MessageID != in.MessageID || got.KeyID != in.KeyID || got.Woken ||
		got.WorkflowID != in.WorkflowID || got.RunDepth != 3 || len(got.DraftContexts) != 0 || !got.ExpiresAt.Equal(at(30)) {
		t.Errorf("the first grant: %+v", got)
	}
	draft := runs.ToolGrant{RequestedBy: uuid.NewV7(), AssistantID: uuid.NewV7(), Place: runs.PlaceCommand,
		DraftContexts: []string{string(assistant.DraftConversation)}, ExpiresAt: at(30)}
	draftRun := uuid.NewV7()
	if err := s.Grants.PutToolGrantTx(ctx, draftRun, draft, at(1)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Grants.ToolGrant(ctx, draftRun))(t); got.Place != runs.PlaceCommand || !slices.Equal(got.DraftContexts, draft.DraftContexts) ||
		got.ChannelID != (uuid.UUID{}) || got.MessageID != (uuid.UUID{}) || got.KeyID != (uuid.UUID{}) {
		t.Errorf("a draft's grant: %+v", got)
	}
	keepRun := uuid.NewV7()
	if err := s.Grants.PutToolGrantTx(ctx, keepRun, runs.ToolGrant{AssistantID: uuid.NewV7(), Place: runs.PlaceUpkeep, ExpiresAt: at(30)}, at(1)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Grants.ToolGrant(ctx, keepRun))(t); got.Place != runs.PlaceUpkeep {
		t.Errorf("an upkeep's grant: %+v", got)
	}
	if _, err := s.Grants.ToolGrant(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown run's grant: %v", err)
	}
	if _, ok := must2(s.Grants.WakeGrantTx(ctx, uuid.NewV7()))(t); ok {
		t.Error("an unknown follow-up wakes a grant")
	}
}

func extendedGrants(t *testing.T, s Stores) {
	ctx, runID := t.Context(), uuid.NewV7()
	if err := s.Grants.PutToolGrantTx(ctx, runID, grant(30), at(1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Grants.ExtendToolGrantTx(ctx, runID, at(50)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Grants.ToolGrant(ctx, runID))(t).ExpiresAt; !got.Equal(at(50)) {
		t.Errorf("extended: %v", got)
	}
	if err := s.Grants.ExtendToolGrantTx(ctx, uuid.NewV7(), at(50)); err != nil {
		t.Errorf("an unknown run's grant: %v", err)
	}
}
