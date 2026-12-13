// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package summaries_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

// A reset deletes the caller's own summaries of the conversation and is
// audited; a key limited to other channels reaches none of them.
func TestAResetDeletesOnlyTheCallersSummariesAndIsAudited(t *testing.T) {
	caller, channel := uuid.NewV7(), uuid.NewV7()
	store := assistanttest.NewSummaries()
	for _, s := range []summaries.Summary{
		{AssistantID: uuid.NewV7(), ChannelID: channel, PersonID: caller, Text: "mine"},
		{AssistantID: uuid.NewV7(), ChannelID: channel, PersonID: uuid.NewV7(), Text: "theirs"},
	} {
		if _, err := store.SaveSummary(t.Context(), s, uuid.UUID{}); err != nil {
			t.Fatal(err)
		}
	}
	log := &audittest.Recorder{}
	s := summaries.NewService(store, log)
	limited := identity.WithPrincipal(t.Context(), identity.Principal{UserID: caller, Channels: []uuid.UUID{uuid.NewV7()}})
	if _, err := s.ConversationSummaries(limited, channel); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a key limited elsewhere: %v", err)
	}
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: caller})
	if err := s.ResetConversationSummaries(ctx, channel); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ConversationSummaries(ctx, channel); err != nil || len(got) != 0 {
		t.Errorf("after the reset: %v, %v", got, err)
	}
	if a := log.Actions(); len(a) != 1 || a[0] != audit.AssistantSummaryReset {
		t.Errorf("audited %v", a)
	}
}
