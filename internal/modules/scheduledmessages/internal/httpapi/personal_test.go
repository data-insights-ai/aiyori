// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
)

// A person's export holds their scheduled messages as the contract
// describes them; their erasure, before chat, takes them.
func TestThePersonalPartExportsAndErasesTheScheduledMessages(t *testing.T) {
	now := time.Now()
	store := scheduledmessagestest.NewStore(func() time.Time { return now })
	person := uuid.NewV7()
	if err := store.InsertScheduled(t.Context(), scheduledmessages.Scheduled{ID: uuid.NewV7(), UserID: person, ChannelID: uuid.NewV7(),
		Markdown: "later", SendAt: now.Add(time.Hour), State: scheduledmessages.StateScheduled, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	part := httpapi.Personal(scheduledmessages.NewService(store, nil, nil, nil))
	if part.Stage != module.StageActing {
		t.Error("a scheduled message posts as the person: it erases before chat")
	}
	got := moduletest.Export(t, scheduledmessages.ModuleName, part, person)
	if len(got.ScheduledMessages) != 1 || got.ScheduledMessages[0].Text != "later" {
		t.Fatalf("exported %+v", got.ScheduledMessages)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	if got = moduletest.Export(t, scheduledmessages.ModuleName, part, person); len(got.ScheduledMessages) != 0 {
		t.Errorf("after the erasure %+v", got.ScheduledMessages)
	}
}
