// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

// A person lists and cancels the tasks for them, the owner those of their
// assistant; another person reaches neither.
func TestTheAssistantTaskOperations(t *testing.T) {
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	ada, bob, bot := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	accounts := moduletest.NewAccounts(ada, bob, bot)
	accounts.Assistants[bot] = ada
	service := tasks.NewService(assistanttest.NewTasks(func() time.Time { return now }), nil, accounts, tasks.WithClock(func() time.Time { return now }))
	as := func(who uuid.UUID) http.Handler {
		return serveHandlers(t, httpapi.NewHandlers(nil, httpapi.Parts{Tasks: service}), who)
	}
	asBot := identity.WithPrincipal(t.Context(), identity.Principal{UserID: bot, Role: identity.RoleMember})
	job, err := service.FollowLongJob(asBot, tasks.NewLongJob{
		For: ada, ChannelID: uuid.NewV7(), ReplyID: uuid.NewV7(), ServerID: uuid.NewV7(), Tool: "files__export", RemoteID: "t1",
	})
	if err != nil {
		t.Fatalf("follow: %v", err)
	}
	h := as(ada)
	list := decode[api.AssistantTaskList](t, do(t, h, http.MethodGet, "/assistant-tasks", nil), http.StatusOK)
	if len(list.Items) != 1 || list.Items[0].Kind != api.AssistantTaskKindConnector || list.Items[0].Tool == nil {
		t.Fatalf("list = %+v", list.Items)
	}
	if mine := decode[api.AssistantTaskList](t, do(t, h, http.MethodGet, "/assistant-tasks?assistantId="+bot.String(), nil), http.StatusOK); len(mine.Items) != 1 {
		t.Fatalf("the owner's list = %+v", mine.Items)
	}
	h = as(bob)
	if rec := do(t, h, http.MethodGet, "/assistant-tasks?assistantId="+bot.String(), nil); rec.Code != http.StatusNotFound {
		t.Fatalf("Bob lists Ada's assistant: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/assistant-tasks/"+job.ID.String(), nil); rec.Code != http.StatusNotFound {
		t.Fatalf("Bob cancels: %d", rec.Code)
	}
	h = as(ada)
	if rec := do(t, h, http.MethodDelete, "/assistant-tasks/"+job.ID.String(), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
}
