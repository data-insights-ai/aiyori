// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calls_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/calls"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
)

// recorder keeps the audit entries.
type recorder struct{ entries []audit.Entry }

func (r *recorder) Record(_ context.Context, e audit.Entry) { r.entries = append(r.entries, e) }

func (r *recorder) actions() []audit.Action {
	out := make([]audit.Action, len(r.entries))
	for i, e := range r.entries {
		out[i] = e.Action
	}
	return out
}

// setup is the calls on fakes: chat in memory, Google Meet set up as the
// fake meeting tool, a person who writes in a channel.
type setup struct {
	t       *testing.T
	store   *meetingstest.Store
	tool    *meetingstest.Tool
	chats   chattest.Chats
	data    *chattest.Store
	audit   *recorder
	calls   *calls.Service
	kept    *meetingstest.Connections
	person  context.Context
	userID  uuid.UUID
	channel chat.ChannelView
	now     time.Time
	// scope is what the grant holds at the next connect.
	scope string
	// apps are the call providers set up at the connectors module.
	apps meetingstest.CallApps
}

func newSetup(t *testing.T) *setup {
	s := &setup{
		t: t, store: meetingstest.NewStore(), tool: meetingstest.NewMeetingTool(), kept: meetingstest.NewConnections(), audit: &recorder{},
		apps: meetingstest.CallApps{meetings.ToolGoogle: true}, now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
	}
	clock := func() time.Time { return s.now }
	s.tool.Clock = clock
	accounts := chattest.Accounts{}
	s.data = chattest.NewStore()
	data := s.data
	s.chats = chattest.WithParts(chat.NewService(data, accounts, membackend.New(), chat.WithClock(clock)), data)
	kek, err := kekstatic.NewKEK("test", bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	connector, err := oauth2.NewConnector(oauth2.NewMemoryStateStore(), oauth2.WithConnectorClock(clock),
		oauth2.WithConnectorRefreshAhead(grants.RefreshAhead), s.tool.TokenClient())
	if err != nil {
		t.Fatal(err)
	}
	core := meetings.NewService(meetings.Ports{
		Store: s.store, Chat: s.chats, Audit: s.audit, Connections: s.kept, CallApps: s.apps,
		Accounts:  identitytest.IntegrationAccounts{Created: func(u identity.User) { accounts[u.ID] = true }, Disabled: func(id uuid.UUID) { accounts[id] = false }},
		Providers: map[meetings.Tool]meetings.Provider{meetings.ToolGoogle: s.tool},
		Secrets:   envelope.NewBox(kek, "apps"), Tokens: envelope.NewBox(kek, "tokens"),
		Principals: meetingstest.NewPrincipals(), OAuth: connector, PublicURL: "https://chat.example.org", Now: clock,
	})
	s.calls = calls.NewService(core, connections.NewService(core))
	s.userID = uuid.NewV7()
	accounts[s.userID] = true
	s.person = identity.WithPrincipal(t.Context(), identity.Principal{UserID: s.userID, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	if s.channel, err = s.chats.CreateChannel(s.person, channels.NewChannel{Name: "standup", Kind: chat.KindPublic}); err != nil {
		t.Fatal(err)
	}
	return s
}

// connect is the person having connected their Google account under
// Settings → Connectors; its access token is access-1.
func (s *setup) connect() meetings.Connection {
	s.t.Helper()
	s.tool.Users["access-1"] = "ada@example.org"
	return s.kept.Connect(meetings.Connection{
		UserID: s.userID, Tool: meetings.ToolGoogle, Account: "ada@example.org", Scopes: s.scope, CreatedAt: s.now,
	}, "access-1")
}

func (s *setup) at() module.SlashContext {
	return module.SlashContext{Caller: identity.Principal{UserID: s.userID, Role: identity.RoleMember}, Channel: s.channel}
}

// /meet with a connection creates the call in the person's name and posts
// its card as their message: title, link, no token.
func TestMeetPostsTheCallsCard(t *testing.T) {
	s := newSetup(t)
	s.connect()
	commands := calls.NewCommands(s.calls)
	if list, err := commands.Commands(s.person, s.at()); err != nil || len(list) != 1 || list[0].Name != "meet" {
		t.Fatalf("menu %+v %v", list, err)
	}
	res, ok, err := commands.Run(s.person, s.at(), module.SlashRun{Name: "meet", Arguments: " Weekly "})
	if err != nil || !ok || res.Visibility != module.SlashPublic {
		t.Fatalf("%+v %v %v", res, ok, err)
	}
	made := s.tool.Calls()
	if len(made) != 1 || made[0].As.UserID != s.userID || made[0].As.Access != "access-1" {
		t.Fatalf("calls %+v", made)
	}
	m, err := s.chats.Message(s.person, res.MessageID)
	if err != nil || m.AuthorID != s.userID || len(m.Cards) != 1 {
		t.Fatalf("%+v %v", m, err)
	}
	c := m.Cards[0]
	if c.Title != "Weekly" || c.TitleLink != made[0].Call.URL || !strings.Contains(c.Footer, "Google Meet") || strings.Contains(c.Text+c.Footer, "access") {
		t.Errorf("card %+v", c)
	}
	if !slices.Equal(s.audit.actions(), []audit.Action{audit.MeetingCallCreated}) {
		t.Errorf("audit %v", s.audit.actions())
	}
}

// The operation creates the same with an API key, in a thread when asked,
// and names the call and its message.
func TestTheOperationCreatesTheCallWithAKey(t *testing.T) {
	s := newSetup(t)
	s.connect()
	root, err := s.chats.Post(s.person, s.channel.ID, chat.NewMessage{Markdown: "Sync?"})
	if err != nil {
		t.Fatal(err)
	}
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: s.userID, Role: identity.RoleMember, KeyID: uuid.NewV7()})
	posted, err := s.calls.CreateCall(key, s.channel.ID, calls.CallInput{ThreadRootID: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	if posted.Call.Tool != meetings.ToolGoogle || posted.Message.ThreadRootID != root.ID || posted.Message.Cards[0].Title != "Google Meet" {
		t.Errorf("%+v", posted)
	}
	if _, err := s.calls.CreateCall(key, s.channel.ID, calls.CallInput{Title: strings.Repeat("x", 201)}); !errors.Is(err, meetings.ErrInvalidInput) {
		t.Errorf("a long title: %v", err)
	}
}

// Without a connection, the command answers its author alone with the
// link to the page that connects and then creates the call.
func TestAMissingConnectionIsAskedFor(t *testing.T) {
	s := newSetup(t)
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); !meetings.IsNotConnected(err) {
		t.Fatalf("no connection: %v", err)
	}
	res, ok, err := calls.NewCommands(s.calls).Run(s.person, s.at(), module.SlashRun{Name: "meet", Arguments: "Weekly"})
	if err != nil || !ok || res.Visibility != module.SlashPrivate ||
		!strings.Contains(res.Markdown, "https://chat.example.org/meetings/connect?") || !strings.Contains(res.Markdown, "title=Weekly") {
		t.Fatalf("%+v %v %v", res, ok, err)
	}
}

// A grant Google refused asks the person to connect again, and nothing
// is posted.
func TestARefusedGrantAsksToConnectAgain(t *testing.T) {
	s := newSetup(t)
	s.kept.Refuse(s.connect())
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); !meetings.IsNotConnected(err) {
		t.Fatalf("refused grant: %v", err)
	}
	if len(s.tool.Calls()) != 0 {
		t.Error("a call was made with a refused grant")
	}
}

// Without Google's app at the connectors module /meet leaves the menu.
func TestRemovingTheToolTakesMeetFromTheMenu(t *testing.T) {
	s := newSetup(t)
	s.connect()
	s.apps[meetings.ToolGoogle] = false
	if list, _ := calls.NewCommands(s.calls).Commands(s.person, s.at()); len(list) != 0 {
		t.Errorf("menu %+v", list)
	}
}
