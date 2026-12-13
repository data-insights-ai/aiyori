// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/calls"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/feeds"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/transcripts"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
)

// harness is the service on fakes: chat in memory, a meeting tool set up
// as Zoom with its token endpoint in memory, sealers over a test key.
type harness struct {
	t          *testing.T
	store      *meetingstest.Store
	accounts   chattest.Accounts
	chats      chattest.Chats
	chatData   *chattest.Store
	tool       *meetingstest.Tool
	kinds      meetingstest.Kinds
	principals meetingstest.Principals
	service    *meetings.Service
	feeds      *feeds.Service
	calls      *calls.Service
	conns      *connections.Service
	kept       *meetingstest.Connections
	// callApps are the call providers set up at the connectors module.
	callApps meetingstest.CallApps
	imports  *transcripts.Service
	now      time.Time
	// log is what the service logged.
	log *bytes.Buffer
}

func newHarness(t *testing.T, demo bool) *harness {
	h := &harness{
		t: t, store: meetingstest.NewStore(), accounts: chattest.Accounts{}, tool: meetingstest.NewMeetingTool(), kept: meetingstest.NewConnections(),
		callApps: meetingstest.CallApps{},
		kinds:    meetingstest.Kinds{}, principals: meetingstest.NewPrincipals(), now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC), log: &bytes.Buffer{},
	}
	clock := func() time.Time { return h.now }
	h.chatData = chattest.NewStore()
	core := chat.NewService(h.chatData, h.accounts, membackend.New(), chat.WithClock(clock))
	h.chats = chattest.WithParts(core, h.chatData)
	kek, err := kekstatic.NewKEK("test", bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	connector, err := oauth2.NewConnector(oauth2.NewMemoryStateStore(), oauth2.WithConnectorClock(clock),
		oauth2.WithConnectorRefreshAhead(grants.RefreshAhead), h.tool.TokenClient())
	if err != nil {
		t.Fatal(err)
	}
	h.service = meetings.NewService(meetings.Ports{
		Store: h.store, Chat: h.chats, Connections: h.kept, CallApps: h.callApps,
		Accounts: identitytest.IntegrationAccounts{
			Created: func(u identity.User) { h.accounts[u.ID] = true }, Disabled: func(id uuid.UUID) { h.accounts[id] = false },
		},
		Tools:     map[meetings.Tool]meetings.Client{meetings.ToolZoom: h.tool},
		Providers: map[meetings.Tool]meetings.Provider{meetings.ToolGoogle: h.tool},
		Secrets:   envelope.NewBox(kek, "apps"), Tokens: envelope.NewBox(kek, "tokens"),
		Kinds: h.kinds, Principals: h.principals, OAuth: connector, PublicURL: "https://chat.example.org", Demo: demo, Now: clock,
		Logger: slog.New(slog.NewTextHandler(h.log, nil)),
	})
	h.feeds = feeds.NewService(h.service)
	h.conns = connections.NewService(h.service)
	h.calls = calls.NewService(h.service, h.conns)
	h.imports = transcripts.NewService(h.service, h.feeds, h.conns)
	h.tool.Clock = clock
	return h
}

func (h *harness) person(role identity.Role) (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	h.accounts[id] = true
	return identity.WithPrincipal(h.t.Context(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()}), id
}

func (h *harness) member() (context.Context, uuid.UUID) { return h.person(identity.RoleMember) }
func (h *harness) admin() (context.Context, uuid.UUID)  { return h.person(identity.RoleAdmin) }

func (h *harness) channel(ctx context.Context, name string, kind chat.Kind) chat.ChannelView {
	h.t.Helper()
	c, err := h.chats.CreateChannel(ctx, channels.NewChannel{Name: name, Kind: kind})
	if err != nil {
		h.t.Fatalf("create %s: %v", name, err)
	}
	return c
}
