// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
)

// A person's export holds their reminders as the contract describes them;
// their erasure, before notify's, takes them.
func TestThePersonalPartExportsAndErasesTheReminders(t *testing.T) {
	now := time.Now()
	store := reminderstest.NewStore(func() time.Time { return now })
	person := uuid.NewV7()
	err := store.InsertReminder(t.Context(), reminders.Reminder{ID: uuid.NewV7(), UserID: person, Text: "call back", RemindAt: now.Add(time.Hour), CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	part := httpapi.Personal(reminders.NewService(store, nil, nil))
	if part.Stage != module.StageActing {
		t.Error("a reminder asks notify for its person: it erases before notify")
	}
	got := moduletest.Export(t, reminders.ModuleName, part, person)
	if len(got.Reminders) != 1 || got.Reminders[0].Text != "call back" || got.Reminders[0].MessageId != nil {
		t.Fatalf("exported %+v", got.Reminders)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	if got = moduletest.Export(t, reminders.ModuleName, part, person); len(got.Reminders) != 0 {
		t.Errorf("after the erasure %+v", got.Reminders)
	}
}
