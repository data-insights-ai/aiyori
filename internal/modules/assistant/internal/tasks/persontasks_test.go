// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

// A person sets a recurring task of their own assistant, such as the
// morning summary offered when they set it up; nobody sets one of
// someone else's assistant, nor a key limited to channels or one that
// cannot write the direct conversation the task answers in.
func TestAPersonSetsARecurringTaskOfTheirOwnAssistant(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Person()
	bob, _ := h.Person()
	_, botID := h.Assistant(adaID)
	in := tasks.NewRecurring{
		Instruction: "Summarize what happened since yesterday.", First: h.Now.Add(time.Hour), Repeat: tasks.RepeatWeekdays, TimeZone: "Europe/Vienna",
	}
	task, err := h.Service.SetRecurring(ada, botID, in)
	if err != nil || task.Kind != tasks.KindRecurring || task.UserID != adaID || task.AssistantID != botID {
		t.Fatalf("Ada's task: %+v %v", task, err)
	}
	if _, err := h.Service.SetRecurring(bob, botID, in); !errors.Is(err, tasks.ErrNotFound) {
		t.Errorf("Bob set a task of Ada's assistant: %v", err)
	}
	limited := channelKey(t, adaID)
	if _, err := h.Service.SetRecurring(limited, botID, in); !errors.Is(err, tasks.ErrForbidden) {
		t.Errorf("a key limited to channels set a task: %v", err)
	}
	key := func(scopes ...string) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: adaID, Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: scopes})
	}
	if _, err := h.Service.SetRecurring(key(identity.ScopeAssistantWrite), botID, in); !errors.Is(err, tasks.ErrForbidden) {
		t.Errorf("a key without chat:write set a task: %v", err)
	}
	if _, err := h.Service.SetRecurring(key(identity.ScopeAssistantWrite, identity.ScopeChatWrite), botID, in); err != nil {
		t.Errorf("a key with chat:write: %v", err)
	}
	in.Repeat = "hourly"
	if _, err := h.Service.SetRecurring(ada, botID, in); !errors.Is(err, tasks.ErrInvalidInput) {
		t.Errorf("an hourly task: %v", err)
	}
	if len(h.Store.Events()) == 0 {
		t.Error("no agent-tasks.changed")
	}
}

// A recurring task the upgrade copied into a workflow is canceled as its
// workflow: canceling it here would leave the workflow running.
func TestACopiedTaskIsCanceledAsItsWorkflow(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Person()
	_, botID := h.Assistant(adaID)
	in := tasks.NewRecurring{Instruction: "Summarize the day.", First: h.Now.Add(time.Hour), Repeat: tasks.RepeatDaily, TimeZone: "Europe/Vienna"}
	task, err := h.Service.SetRecurring(ada, botID, in)
	if err != nil {
		t.Fatal(err)
	}
	h.Store.MarkCopied(task.ID)
	err = h.Service.CancelAgentTask(ada, task.ID)
	if !errors.Is(err, tasks.ErrConflict) {
		t.Errorf("a copied task canceled: %v", err)
	}
}
