// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Shared channels leave direct ones out, which DirectChannelsOf lists.
func TestSharedChannelsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	rooms := channels.New(service, store)
	asAda := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	team, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "team", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.AddMember(asAda, team.ID, bob); err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "alone", Kind: chat.KindPublic}); err != nil {
		t.Fatal(err)
	}
	over, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "over", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.AddMember(asAda, over.ID, bob); err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.UpdateChannel(asAda, over.ID, channels.ChannelChange{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	direct, err := rooms.OpenDirect(asAda, []uuid.UUID{bob})
	if err != nil {
		t.Fatal(err)
	}
	page, err := rooms.SharedChannels(asAda, bob, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != team.ID {
		t.Errorf("shared %+v, %v", page.Items, err)
	}
	// The direct conversations of bob, whose partners hear of his account.
	if got, err := store.DirectChannelsOf(t.Context(), bob); err != nil || len(got) != 1 || got[0].ID != direct.ID {
		t.Errorf("direct %+v, %v", got, err)
	}
}
