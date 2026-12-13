// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/acknowledging"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A message's priority, its acknowledgements and their export against the
// real schema, as the app login; a reply with a priority is refused by
// the schema too.
func TestPriorityAndAcknowledgementsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	rooms, posts, acks := channels.New(service, store), messages.New(service, store), acknowledging.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	c := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	must(rooms.Join(asBob, c.ID))(t)
	urgent := chat.Priority{Level: chat.PriorityUrgent, RequestAck: true}
	root := must(posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "read this", Priority: urgent}))(t)
	if err := acks.Acknowledge(asBob, root.ID); err != nil {
		t.Fatal(err)
	}
	m := must(service.Message(asAda, root.ID))(t)
	if m.Priority != urgent || len(m.Acknowledgements) != 1 || m.Acknowledgements[0].UserID != bob {
		t.Errorf("message: %+v %+v", m.Priority, m.Acknowledgements)
	}
	if d := must(store.PersonalData(t.Context(), bob))(t); len(d.Acknowledged) != 1 || d.Acknowledged[0].MessageID != root.ID {
		t.Errorf("bob's acknowledgements in his export: %+v", d.Acknowledged)
	}
	reply := chat.Message{ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: ada, CreatedAt: m.CreatedAt, ThreadRootID: root.ID, Priority: urgent}
	if err := store.InsertMessage(t.Context(), reply); err == nil {
		t.Error("the schema took a reply with a priority")
	}
	if err := posts.Delete(asAda, root.ID); err != nil {
		t.Fatal(err)
	}
	if got := must(store.AcknowledgementsOf(t.Context(), []uuid.UUID{root.ID}))(t); len(got) != 0 {
		t.Errorf("acknowledgements of a deleted message: %+v", got)
	}
}
