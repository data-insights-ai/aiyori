// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions_test

import (
	"context"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The cap counts those a message reaches: tokens of the author and of
// unknown accounts do not use it up.
func TestTheMentionCapCountsOnlyWhoIsReached(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the count below needs it
	tokens := []string{chattest.Mention(adaID)}
	for range mentions.MaxMentions + 5 {
		tokens = append(tokens, chattest.Mention(uuid.NewV7()))
	}
	h.Post(ada, c.ID, strings.Join(append(tokens, chattest.Mention(bobID)), " "))
	if got := mentionsOf(t, h, bob); got != 1 {
		t.Errorf("bob, after 56 tokens that reach nobody: %d mentions", got)
	}
}

// countingAccounts counts the lookups chat makes of identity.
type countingAccounts struct {
	chattest.Accounts
	lookups int
}

func (c *countingAccounts) ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	c.lookups++
	return c.Accounts.ActiveOf(ctx, ids)
}

// However many tokens a message holds, chat asks identity once, about at
// most twice MaxMentions people.
func TestManyTokensMakeOneLookup(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	accounts := &countingAccounts{Accounts: chattest.Accounts{ada: true, bob: true}}
	store := chattest.NewStore()
	service := chat.NewService(store, accounts, membackend.New())
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	}
	c, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	tokens := []string{chattest.Mention(bob)}
	for range 900 { // about as many as the 40,000 characters of a message hold
		tokens = append(tokens, chattest.Mention(uuid.NewV7()))
	}
	accounts.lookups = 0
	if _, err := posts.Post(as(ada), c.ID, chat.NewMessage{Markdown: strings.Join(tokens, " ")}); err != nil {
		t.Fatal(err)
	}
	if accounts.lookups != 1 {
		t.Errorf("901 tokens made %d lookups", accounts.lookups)
	}
}
