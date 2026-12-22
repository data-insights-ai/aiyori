// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

// A recurring task the upgrade copied into a workflow is canceled as its
// workflow: canceling it here would leave the workflow running.
func TestACopiedTaskIsCanceledAsItsWorkflow(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Person()
	_, botID := h.Assistant(adaID)
	task := tasks.AssistantTask{
		ID: uuid.NewV7(), Kind: tasks.KindRecurring, AssistantID: botID, UserID: adaID, Asked: chat.AskedByDirect,
		Instruction: "Summarize the day.", RunAt: h.Now.Add(time.Hour), Repeat: tasks.RepeatDaily, TimeZone: "Europe/Vienna",
		CreatedAt: h.Now, PersonSet: true,
	}
	if err := h.Store.InsertAssistantTask(t.Context(), task); err != nil {
		t.Fatal(err)
	}
	h.Store.MarkCopied(task.ID)
	err := h.Service.CancelAgentTask(ada, task.ID)
	if !errors.Is(err, tasks.ErrConflict) {
		t.Errorf("a copied task canceled: %v", err)
	}
}
