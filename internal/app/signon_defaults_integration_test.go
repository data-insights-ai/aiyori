// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"net/url"
	"slices"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/signontest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// People who join through single sign-on, on an invitation or from a
// listed domain, are in the default channels once the relay ran, as those
// who register a passkey are.
func TestASingleSignOnSignUpJoinsTheDefaultChannels(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := context.Background()
	flow := &signontest.SignOnFlow{Person: signon.SignOnAnswer{Subject: "sub-carol", Email: "carol@example.org", EmailVerified: true, Name: "Carol"}}
	store := identitypostgres.NewStore(pool, identitypostgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() {})))
	ids, err := identity.NewService(store,
		identitytest.NewCeremonies(), &identitytest.Authenticator{},
		adminSettings(identitytest.Limits))
	if err != nil {
		t.Fatal(err)
	}
	signOns := signon.New(ids, store, signon.WithFlow(flow, signontest.Secrets{}))
	chatStore := chatpostgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	chats := chat.NewService(chatStore, ids, membackend.New())
	rooms := channels.New(chats, chatStore)
	asAda := firstAdmin(t, ids, invitations.New(ids, store), accounts.New(ids, store))
	general := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	on := true
	must(rooms.UpdateChannel(asAda, general.ID, channels.ChannelChange{Default: &on}))(t)
	provider := must(signOns.CreateSignOnProvider(asAda, signon.SignOnProviderChange{
		Name: new("Example"), Issuer: new("https://login.example.org"), ClientID: new("aiyori"), ClientSecret: new("s3cret"),
	}))(t)
	must(signOns.UpdateSignOnProvider(asAda, provider.ID, signon.SignOnProviderChange{SignUpDomains: &[]string{"example.org"}}))(t)
	dave := must(invitations.New(ids, store).Invite(asAda, "dave@partner.example", identity.RoleMember))(t)

	signOn := func(start signon.SignOnStart) identity.SignedIn {
		t.Helper()
		must(signOns.StartSignOn(ctx, nil, provider.ID, start))(t)
		out := must(signOns.FinishSignOn(ctx, nil, "Firefox"))(t)
		return *out.SignedIn
	}
	carol := signOn(signon.SignOnStart{})
	flow.Person = signon.SignOnAnswer{Subject: "sub-dave", Email: "dave@partner.example", EmailVerified: true, Name: "Dave"}
	u, err := url.Parse(dave.Link)
	if err != nil {
		t.Fatal(err)
	}
	daveIn := signOn(signon.SignOnStart{InviteToken: u.Fragment})

	relayRealtime(t, pool, realtime.Publisher{Node: quietNode{}, Joined: rooms.JoinDefaults})
	for name, user := range map[string]uuid.UUID{"from the domain": carol.User.ID, "invited": daveIn.User.ID} {
		as := identity.WithPrincipal(ctx, identity.Principal{UserID: user, Role: identity.RoleMember})
		mine := must(rooms.MyChannels(as, uuid.UUID{}, 0, nil))(t)
		if !slices.ContainsFunc(mine.Items, func(c chat.ChannelView) bool { return c.ID == general.ID }) {
			t.Errorf("%s: not in #general: %+v", name, mine.Items)
		}
	}
}

// firstAdmin registers the workspace's first admin with a passkey and
// returns their signed-in context.
func firstAdmin(t *testing.T, ids *identity.Service, invites *invitations.Service, signups *accounts.Service) context.Context {
	t.Helper()
	ctx := context.Background()
	invite := must(invites.Bootstrap(ctx, "ada@example.org", identity.RoleAdmin))(t)
	u, err := url.Parse(invite.Link)
	if err != nil {
		t.Fatal(err)
	}
	start := must(signups.BeginRegistration(ctx, u.Fragment, "Ada", "Laptop"))(t)
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: []byte("ada"), Handle: identitytest.Handle(start.Options)}
	ada := must(signups.FinishRegistration(ctx, start.CeremonyID, answer.Encode(), "Firefox"))(t)
	p, err := ids.Authenticate(ctx, ada.Token)
	if err != nil {
		t.Fatal(err)
	}
	return identity.WithPrincipal(ctx, p)
}

// must is v, or the test's end when err is set.
func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}
