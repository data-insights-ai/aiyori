// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A person's service account reads only where its owner does: only the
// owner adds it to a channel, and it leaves the channel with them. Anyone
// opens a direct conversation with it.
func TestAPersonalServiceAccountGoesWhereItsOwnerGoes(t *testing.T) {
	adaID, bobID, botID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	store := chattest.NewStore()
	accounts := chattest.PersonalServiceAccounts{
		Accounts: chattest.Accounts{adaID: true, bobID: true, botID: true}, Owners: map[uuid.UUID]uuid.UUID{botID: adaID},
	}
	service := chat.NewService(store, accounts, membackend.New())
	parts := channels.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	ada, bob := as(adaID), as(bobID)

	c, err := parts.CreateChannel(bob, channels.NewChannel{Name: "team", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	_, err = parts.AddMember(bob, c.ID, adaID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = parts.AddMember(bob, c.ID, botID)
	if !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("bob adds ada's account: %v", err)
	}
	_, err = parts.AddMember(ada, c.ID, botID)
	if err != nil {
		t.Fatalf("ada adds her account: %v", err)
	}
	err = parts.RemoveMember(ada, c.ID, adaID)
	if err != nil {
		t.Fatal(err)
	}
	members, err := service.Members(bob, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(members, func(m chat.Member) bool { return m.UserID == botID }) {
		t.Error("ada's account stays after she left")
	}

	_, err = parts.OpenDirect(bob, []uuid.UUID{botID})
	if err != nil {
		t.Errorf("bob writes to ada's account: %v", err)
	}
}

// With its own key a person's service account joins a public channel
// only once its owner is a member.
func TestAPersonalServiceAccountJoinsOnlyWhereItsOwnerIs(t *testing.T) {
	adaID, bobID, botID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	store := chattest.NewStore()
	accounts := chattest.PersonalServiceAccounts{
		Accounts: chattest.Accounts{adaID: true, bobID: true, botID: true}, Owners: map[uuid.UUID]uuid.UUID{botID: adaID},
	}
	parts := channels.New(chat.NewService(store, accounts, membackend.New()), store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	c, err := parts.CreateChannel(as(bobID), channels.NewChannel{Name: "team", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	_, err = parts.Join(as(botID), c.ID)
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("joined without its owner: %v", err)
	}
	_, err = parts.Join(as(adaID), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = parts.Join(as(botID), c.ID)
	if err != nil {
		t.Errorf("joined with its owner in: %v", err)
	}
}

// A person's service account creates no channel with its own key: it
// would be a member, and owner, where its owner is not.
func TestAPersonalServiceAccountCreatesNoChannel(t *testing.T) {
	adaID, botID := uuid.NewV7(), uuid.NewV7()
	store := chattest.NewStore()
	accounts := chattest.PersonalServiceAccounts{
		Accounts: chattest.Accounts{adaID: true, botID: true}, Owners: map[uuid.UUID]uuid.UUID{botID: adaID},
	}
	parts := channels.New(chat.NewService(store, accounts, membackend.New()), store)
	bot := identity.WithPrincipal(t.Context(), identity.Principal{UserID: botID, Role: identity.RoleMember})
	for _, kind := range []chat.Kind{chat.KindPublic, chat.KindPrivate} {
		_, err := parts.CreateChannel(bot, channels.NewChannel{Name: "tools-" + string(kind), Kind: kind})
		if !errors.Is(err, chat.ErrForbidden) {
			t.Errorf("created a %s channel: %v", kind, err)
		}
	}
	ada := identity.WithPrincipal(t.Context(), identity.Principal{UserID: adaID, Role: identity.RoleMember})
	if _, err := parts.CreateChannel(ada, channels.NewChannel{Name: "team", Kind: chat.KindPublic}); err != nil {
		t.Errorf("its owner creates one: %v", err)
	}
}
