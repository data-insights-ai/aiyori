// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/slashcommands"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	"github.com/data-insights-ai/aiyori/internal/egress"

	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"

	"github.com/data-insights-ai/aiyori/internal/egress/egresstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// The service's flows against the real schema, as the app login: every
// query, constraint and grant they need.
func TestIntegrationFlowsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	ada, admin := uuid.NewV7(), uuid.NewV7()
	accounts := chattest.Accounts{ada: true, admin: true}
	chatStore := testdb.ChatStore(pool)
	core := chat.NewService(chatStore, accounts, membackend.New())
	chats := chattest.WithParts(core, chatStore)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	sender := &egresstest.Sender{}
	service, err := integrations.NewService(integrations.Deps{
		Store: store, Chat: chats, Polls: polls.New(core, chatStore), Bodies: chats,
		Sender: sender, Fetcher: integrationstest.Fetcher{}, Hosts: integrationstest.Hosts{},
		Sealer:   integrationstest.NewSealer(),
		Accounts: identitytest.ServiceAccounts{IntegrationAccounts: identitytest.IntegrationAccounts{Created: func(u identity.User) { accounts[u.ID] = true }}},
		SecretOf: func(salt []byte) string { return egress.SecretOf(bytes.Repeat([]byte{1}, 32), salt) }, PublicURL: "https://chat.example.org",
	}, integrations.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asAdmin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: admin, Role: identity.RoleAdmin})

	c, err := chats.CreateChannel(asAda, channels.NewChannel{Name: "ops", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	hooks := webhooks.NewService(service, integrationstest.Creators{Accounts: accounts}, nil)
	old := legacy{service: service, chats: chats, accounts: accounts}
	webhookLifecycle(t, hooks, old, asAda, c.ID)
	deliveries(t, hooks, old, store, chats, asAda, c.ID)
	commands(t, slashcommands.NewService(service, hooks), old, asAdmin)
}

// legacy stores webhooks and commands as release 0.4.9 created them: no
// operation creates one since 0.5.0, but its rows are still served
// (ADR 0037).
type legacy struct {
	service  *integrations.Service
	chats    chattest.Chats
	accounts chattest.Accounts
}

func (l legacy) store(t *testing.T, ctx context.Context, i integrations.Integration, e integrations.Event) integrations.Issued {
	t.Helper()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i.ID, i.AccountID, i.CreatedBy, i.CreatedAt = uuid.NewV7(), uuid.NewV7(), p.UserID, time.Now()
	l.accounts[i.AccountID] = true
	if i.ChannelID != (uuid.UUID{}) {
		if _, err := l.chats.AddMember(ctx, i.ChannelID, i.AccountID); err != nil {
			t.Fatal(err)
		}
	}
	issued, err := l.service.Issue(&i)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.service.Insert(ctx, e, i); err != nil {
		t.Fatal(err)
	}
	return issued
}

func webhookLifecycle(t *testing.T, service *webhooks.Service, old legacy, ctx context.Context, channelID uuid.UUID) {
	t.Helper()
	in := old.store(t, ctx, integrations.Integration{Kind: integrations.KindIncoming, Name: "Bot", ChannelID: channelID}, integrations.WebhooksEvent(channelID))
	if err := service.VerifyToken(ctx, in.ID, in.Secret); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Receive(ctx, in.ID, webhooks.IncomingMessage{Markdown: "from outside"}); err != nil {
		t.Errorf("receive: %v", err)
	}
	if err := old.service.Delete(ctx, integrations.WebhooksEvent(channelID), in.Integration); err != nil {
		t.Errorf("delete: %v", err)
	}
}

func deliveries(t *testing.T, service *webhooks.Service, old legacy, store *postgres.Store, chats chattest.Chats, ctx context.Context, channelID uuid.UUID) {
	t.Helper()
	out := old.store(t, ctx, integrations.Integration{
		Kind: integrations.KindOutgoing, Name: "CI", ChannelID: channelID, URL: "https://ci.example.org/", TriggerWords: []string{"deploy"},
	}, integrations.WebhooksEvent(channelID))
	m, err := chats.Post(ctx, channelID, chat.NewMessage{Markdown: "deploy prod"})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := service.MessagePosted(ctx, channelID, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := service.DeliverDue(ctx); n != 1 || err != nil {
		t.Fatalf("delivered %d, %v", n, err)
	}
	page, err := old.service.Deliveries(ctx, out.ID, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].Status != egress.DeliveryDelivered || page.Items[0].StatusCode != 204 {
		t.Errorf("log %+v, %v", page.Items, err)
	}
	if n, err := store.DeleteDeliveriesBefore(ctx, time.Now().Add(time.Hour)); n != 1 || err != nil {
		t.Errorf("cleanup %d, %v", n, err)
	}
}

func commands(t *testing.T, service *slashcommands.Service, old legacy, ctx context.Context) {
	t.Helper()
	cmd := old.store(t, ctx, integrations.Integration{
		Kind: integrations.KindCommand, Name: "deploy", Description: "Deploy", ArgumentHint: "<env>", URL: "https://cmd.example.org/",
		Visibility: module.SlashPublic, Privileged: true,
	}, integrations.CommandsEvent())
	names, err := service.Registered().Names(ctx)
	if err != nil || len(names) != 1 || names[0] != "deploy" {
		t.Errorf("commands %v, %v", names, err)
	}
	if err := old.service.Delete(ctx, integrations.CommandsEvent(), cmd.Integration); err != nil {
		t.Errorf("delete: %v", err)
	}
}
