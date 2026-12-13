// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

// A person reads and resets the summaries of their own direct
// conversation, never another's.
func TestAPersonReadsAndResetsTheSummaryOfTheirDirectConversation(t *testing.T) {
	caller, channel := uuid.NewV7(), uuid.NewV7()
	store := assistanttest.NewSummaries()
	mine := summaries.Summary{
		AssistantID: uuid.NewV7(), ChannelID: channel, PersonID: caller, Text: "The locker code is 4711.",
		Through: uuid.NewV7(), Messages: []uuid.UUID{uuid.NewV7(), uuid.NewV7()}, UpdatedAt: time.Now(),
	}
	theirs := summaries.Summary{AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7(), PersonID: uuid.NewV7(), Text: "secret"}
	for _, s := range []summaries.Summary{mine, theirs} {
		if _, err := store.SaveSummary(t.Context(), s, uuid.UUID{}); err != nil {
			t.Fatal(err)
		}
	}
	log := &audittest.Recorder{}
	h := serveHandlers(t, httpapi.NewHandlers(nil, httpapi.Parts{Summaries: summaries.NewService(store, log)}), caller)
	got := decode[api.ConversationSummaryList](t, do(t, h, http.MethodGet, "/channels/"+channel.String()+"/summaries", nil), http.StatusOK)
	if len(got.Items) != 1 || got.Items[0].Text != mine.Text || got.Items[0].Messages != 2 || uuid.UUID(got.Items[0].ThroughId) != mine.Through {
		t.Errorf("listed %+v", got)
	}
	other := decode[api.ConversationSummaryList](t, do(t, h, http.MethodGet, "/channels/"+theirs.ChannelID.String()+"/summaries", nil), http.StatusOK)
	if len(other.Items) != 0 {
		t.Errorf("another's: %+v", other)
	}
	if rec := do(t, h, http.MethodDelete, "/channels/"+channel.String()+"/summaries", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d", rec.Code)
	}
	if _, found, _ := store.Summary(t.Context(), mine.SummaryKey); found {
		t.Error("the summary stays after the reset")
	}
	if _, found, _ := store.Summary(t.Context(), theirs.SummaryKey); !found {
		t.Error("another's summary is gone")
	}
	if e := log.Entries(); len(e) != 1 || e[0].Action != audit.AssistantSummaryReset || e[0].Actor != caller {
		t.Errorf("audit %+v", e)
	}
}
