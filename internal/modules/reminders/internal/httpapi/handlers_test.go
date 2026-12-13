// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
)

// A reminder of a message is set, listed, read only by its person and
// done; a time past is refused with 422.
func TestTheReminderOperations(t *testing.T) {
	h := reminderstest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Service)
	ada, _ := h.Person()
	bob, _ := h.Person()
	message := h.Post(ada, h.Channel(ada, "general").ID, "hi")
	created, err := handlers.CreateReminder(ada, api.CreateReminderRequestObject{Body: &api.CreateReminderJSONRequestBody{
		MessageId: new(types.UUID(message.ID)), RemindAt: h.Now.Add(20 * time.Minute),
	}})
	apitest.Answer(t, created)
	if err != nil {
		t.Fatal(err)
	}
	r := api.Reminder(created.(api.CreateReminder201JSONResponse))
	if r.MessageId == nil || *r.MessageId != types.UUID(message.ID) || r.Due {
		t.Errorf("reminder: %+v", r)
	}
	list, err := handlers.ListReminders(ada, api.ListRemindersRequestObject{})
	apitest.Answer(t, list)
	if err != nil || len(list.(api.ListReminders200JSONResponse).Items) != 1 {
		t.Errorf("list: %+v, %v", list, err)
	}
	getReminder, err := handlers.GetReminder(bob, api.GetReminderRequestObject{ReminderId: r.Id})
	apitest.Answer(t, getReminder)
	if statusOf(err) != http.StatusNotFound {
		t.Errorf("Bob reads Ada's: %v", err)
	}
	past := api.CreateReminderJSONRequestBody{RemindAt: h.Now.Add(-time.Hour), Text: new("x")}
	createReminder, err := handlers.CreateReminder(bob, api.CreateReminderRequestObject{Body: &past})
	apitest.Answer(t, createReminder)
	if statusOf(err) != http.StatusUnprocessableEntity {
		t.Errorf("a time past: %v", err)
	}
	completeReminder, err := handlers.CompleteReminder(ada, api.CompleteReminderRequestObject{ReminderId: r.Id})
	apitest.Answer(t, completeReminder)
	if err != nil {
		t.Errorf("done: %v", err)
	}
}

func statusOf(err error) int {
	status, _ := httpapi.Status(err)
	return status
}

// The errors that name a field, a limit or a scope reach the client.
func TestTheModulesErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		reminders.ErrNotFound: http.StatusNotFound, reminders.ErrForbidden: http.StatusForbidden,
		reminders.ErrInvalidInput: http.StatusUnprocessableEntity, reminders.ErrConflict: http.StatusConflict,
	} {
		if got, ok := httpapi.Status(err); !ok || got != want || (want != http.StatusNotFound) != httpapi.Detail(err) {
			t.Errorf("%v: %d", err, got)
		}
	}
}
