// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A message a person's own workflow posted keeps its mark, which the
// schema bounds: a name of 1 to 80 characters. The run that posted it
// stays too, though the message is no answer.
func TestAWorkflowsMarkStaysWithTheMessageInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada := uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New())
	rooms, posts := channels.New(service, store), messages.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	general := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	mark := &chat.Automation{WorkflowID: uuid.NewV7(), Name: strings.Repeat("🌅", 80), RunDepth: 5}
	run := chat.WorkflowRun{WorkflowID: mark.WorkflowID, ID: uuid.NewV7(), Depth: 5}
	posted := must(posts.Post(asAda, general.ID, chat.NewMessage{Markdown: "Good morning", Automation: mark, Run: run}))(t)
	got := must(store.MessageByID(t.Context(), posted.ID))(t)
	if got.Automation == nil || *got.Automation != *mark || got.AuthorID != ada || got.Answer.State != "" || got.Answer.WorkflowRun != run.ID {
		t.Errorf("read back %+v, %+v", got.Automation, got.Answer)
	}
	plain := must(posts.Post(asAda, general.ID, chat.NewMessage{Markdown: "By hand"}))(t)
	if m := must(store.MessageByID(t.Context(), plain.ID))(t); m.Automation != nil {
		t.Errorf("a typed message carries %+v", m.Automation)
	}
	for _, name := range []string{"", strings.Repeat("x", 81)} {
		bad := chat.NewMessage{Markdown: "x", Automation: &chat.Automation{WorkflowID: uuid.NewV7(), Name: name}}
		if _, err := posts.Post(asAda, general.ID, bad); err == nil {
			t.Errorf("a mark named %q was stored", name)
		}
	}
}
