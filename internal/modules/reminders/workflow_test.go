// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminders_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
)

// A workflow's reminders count toward the person's own bound and never
// toward the action items' bound: the person's items are still reminded
// once a workflow filled their list, and a workflow cannot remind past it.
func TestAWorkflowsRemindersCountAsThePersonsOwn(t *testing.T) {
	h := reminderstest.NewHarness(t)
	ada, adaID := h.Person()
	flow, flowID := h.Person() // stands in for a workflow's account
	general := h.Channel(ada, "general")
	item := h.Post(ada, general.ID, "Ada ships it")
	at := h.Now.Add(time.Hour)
	for i := range reminders.MaxReminders {
		r, err := h.Service.RemindFromWorkflow(flow, adaID, reminders.NewReminder{Text: "from the workflow", RemindAt: at})
		if err != nil || r.ForItem || r.SetBy != flowID {
			t.Fatalf("workflow reminder %d = %+v, %v; want one the workflow set, no item's", i, r, err)
		}
	}
	if _, err := h.Service.RemindFromWorkflow(flow, adaID, reminders.NewReminder{Text: "one more", RemindAt: at}); !errors.Is(err, reminders.ErrConflict) {
		t.Fatalf("past the person's bound: %v", err)
	}
	if _, err := h.Service.Remind(ada, reminders.NewReminder{Text: "mine", RemindAt: at}); !errors.Is(err, reminders.ErrConflict) {
		t.Fatalf("the workflow's reminders are not the person's own: %v", err)
	}
	if r, err := h.Service.RemindOf(ada, adaID, reminders.NewReminder{MessageID: item.ID, RemindAt: at}); err != nil || !r.ForItem {
		t.Errorf("an item's reminder = %+v, %v; want it within the items' own bound", r, err)
	}
}

// A workflow's account keeps at most MaxPerWorkflow pending reminders
// across everyone it reminds.
func TestAWorkflowsRemindersAreBounded(t *testing.T) {
	h := reminderstest.NewHarness(t)
	flow, _ := h.Person()
	at := h.Now.Add(time.Hour)
	people := reminders.MaxPerWorkflow/reminders.MaxReminders + 1
	set := 0
	for range people {
		_, id := h.Person()
		for range reminders.MaxReminders {
			if set == reminders.MaxPerWorkflow {
				break
			}
			if _, err := h.Service.RemindFromWorkflow(flow, id, reminders.NewReminder{Text: "x", RemindAt: at}); err != nil {
				t.Fatalf("reminder %d: %v", set, err)
			}
			set++
		}
	}
	_, someone := h.Person()
	if _, err := h.Service.RemindFromWorkflow(flow, someone, reminders.NewReminder{Text: "x", RemindAt: at}); !errors.Is(err, reminders.ErrConflict) {
		t.Errorf("past the workflow's bound: %v, want ErrConflict", err)
	}
}

// awayAccounts cannot say who may act now, as while the database is away.
type awayAccounts struct{ reminders.Accounts }

func (awayAccounts) PrincipalOf(context.Context, uuid.UUID, uuid.UUID) (identity.Principal, error) {
	return identity.Principal{}, errors.New("connection lost")
}

// A person who could not be looked up is not refused: whoever set the
// reminder tries again.
func TestAFailedLookupIsNoRefusal(t *testing.T) {
	h := reminderstest.NewHarness(t)
	flow, _ := h.Person()
	_, ada := h.Person()
	s := reminders.NewService(h.Store, h.Chats.Chats, awayAccounts{h.Accounts}, reminders.WithClock(h.Clock))
	in := reminders.NewReminder{Text: "x", RemindAt: h.Now.Add(time.Hour)}
	for name, remind := range map[string]func(context.Context, uuid.UUID, reminders.NewReminder) (reminders.Reminder, error){
		"workflow": s.RemindFromWorkflow, "item": s.RemindOf,
	} {
		_, err := remind(flow, ada, in)
		if err == nil || errors.Is(err, reminders.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Only pending reminders count toward a workflow's bound: those that fell
// due and that nobody dealt with never stop it from reminding people.
func TestADueReminderFreesItsWorkflow(t *testing.T) {
	h := reminderstest.NewHarness(t)
	flow, _ := h.Person()
	in := reminders.NewReminder{Text: "x", RemindAt: h.Now.Add(time.Hour)}
	for range reminders.MaxPerWorkflow / reminders.MaxReminders {
		_, id := h.Person()
		for range reminders.MaxReminders {
			if _, err := h.Service.RemindFromWorkflow(flow, id, in); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, last := h.Person()
	if _, err := h.Service.RemindFromWorkflow(flow, last, in); !errors.Is(err, reminders.ErrConflict) {
		t.Fatalf("past the bound: %v", err)
	}
	h.Now = in.RemindAt
	for h.Run() > 0 {
	}
	in.RemindAt = h.Now.Add(time.Hour)
	if _, err := h.Service.RemindFromWorkflow(flow, last, in); err != nil {
		t.Errorf("with every earlier one due: %v", err)
	}
}
