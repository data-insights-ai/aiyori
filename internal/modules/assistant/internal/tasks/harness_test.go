// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

// harness is the tasks service on the real chat service, both on
// in-memory stores and one fake clock.
type harness struct {
	*moduletest.Chats
	Store   *assistanttest.Tasks
	Service *tasks.Service
}

func newHarness(t testing.TB) *harness {
	h := &harness{Chats: moduletest.NewChats(t)}
	h.Store = assistanttest.NewTasks(h.Clock)
	h.Service = tasks.NewService(h.Store, h.Parts, h.Accounts, tasks.WithClock(h.Clock))
	return h
}

// Run runs the round once and returns how many tasks it woke.
func (h *harness) Run() int {
	h.T.Helper()
	n, err := h.Service.RunDue(h.T.Context())
	if err != nil {
		h.T.Fatalf("run due: %v", err)
	}
	return n
}

// channelKey is person's API key limited to one channel.
func channelKey(t testing.TB, person uuid.UUID) context.Context {
	return identity.WithPrincipal(t.Context(), identity.Principal{
		UserID: person, Role: identity.RoleMember, KeyID: uuid.NewV7(), Channels: []uuid.UUID{uuid.NewV7()},
	})
}
