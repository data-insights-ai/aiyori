// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"bytes"
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"

	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"

	"github.com/data-insights-ai/aiyori/internal/egress/egresstest"

	"github.com/data-insights-ai/aiyori/internal/module"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/slashcommands"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// testKey derives the signing secrets.
var testKey = bytes.Repeat([]byte{7}, 32)

// Harness is the integrations module on fakes, with the chat core it posts
// to and a clock a test moves, so a test drives the module end to end
// without a database.
type Harness struct {
	T        testing.TB
	Store    *Store
	Accounts chattest.Accounts
	// Roles are the people's roles, as Person made them.
	Roles map[uuid.UUID]identity.Role
	Chats *chat.Service
	// Workspace are the workspace's rules chat reads, which a test may
	// change (who creates polls).
	Workspace *chattest.Workspace
	// Parts is the core with the parts the module's port spans.
	Parts    chattest.Chats
	ChatData *chattest.Store
	Sender   *egresstest.Sender
	Fetcher  Fetcher
	// Hosts are the internal hosts an admin listed.
	Hosts    Hosts
	Service  *integrations.Service
	Webhooks *webhooks.Service
	Commands *slashcommands.Service
	Now      time.Time
	// ServiceAccounts are the service accounts identity knows
	// (ServiceAccount made them); KeyReads the conversations one of each
	// one's API keys reads.
	ServiceAccounts map[uuid.UUID]identity.User
	KeyReads        map[uuid.UUID][]uuid.UUID
	// Assistants are accounts the chat knows as assistants.
	Assistants map[uuid.UUID]bool
	// AdminsCreate is a workspace that lets only admins create service
	// accounts.
	AdminsCreate bool
}

// NewHarness builds a Harness for t, its service built with opts.
func NewHarness(t testing.TB, opts ...integrations.Option) *Harness {
	h := &Harness{
		T: t, Store: NewStore(), Accounts: chattest.Accounts{}, Roles: map[uuid.UUID]identity.Role{}, Sender: &egresstest.Sender{},
		Fetcher: Fetcher{}, Hosts: Hosts{}, Now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC),
		ServiceAccounts: map[uuid.UUID]identity.User{}, KeyReads: map[uuid.UUID][]uuid.UUID{}, Assistants: map[uuid.UUID]bool{},
	}
	clock := func() time.Time { return h.Now }
	h.ChatData = chattest.NewStore()
	h.Workspace = chattest.OpenWorkspace(20)
	h.Workspace.W.Invitations, h.Workspace.W.EmojiCreation, h.Workspace.W.LinkPreviews = identity.WhoAdmins, identity.WhoEveryone, true
	h.Chats = chat.NewService(h.ChatData, kinds{h.Accounts, h}, membackend.New(), chat.WithClock(clock), chat.WithWorkspace(h.Workspace))
	h.Parts = chattest.WithParts(h.Chats, h.ChatData)
	service, err := integrations.NewService(integrations.Deps{
		Store: h.Store, Chat: h.Parts, Polls: polls.New(h.Chats, h.ChatData), Bodies: h.Chats, Sender: h.Sender, Fetcher: h.Fetcher, Hosts: h.Hosts,
		Sealer:   NewSealer(),
		SecretOf: func(salt []byte) string { return egress.SecretOf(testKey, salt) },
		Accounts: identitytest.ServiceAccounts{
			IntegrationAccounts: identitytest.IntegrationAccounts{
				Created: func(u identity.User) { h.Accounts[u.ID] = true }, Disabled: func(id uuid.UUID) { h.Accounts[id] = false },
			},
			Users: h.ServiceAccounts, Reads: h.KeyReads, AdminsCreate: &h.AdminsCreate,
		},
		PublicURL: "https://chat.example.org",
	}, append([]integrations.Option{integrations.WithClock(clock)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	h.Service = service
	h.Webhooks = webhooks.NewService(service, Creators{Accounts: h.Accounts, Roles: h.Roles}, changes.New(h.Chats, h.ChatData))
	h.Commands = slashcommands.NewService(service, h.Webhooks)
	return h
}

// Person is a signed-in account of role and its id.
func (h *Harness) Person(role identity.Role) (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	h.Accounts[id], h.Roles[id] = true, role
	return identity.WithPrincipal(h.T.Context(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()}), id
}

// Member is a signed-in member and its id.
func (h *Harness) Member() (context.Context, uuid.UUID) { return h.Person(identity.RoleMember) }

// Admin is a signed-in admin and its id.
func (h *Harness) Admin() (context.Context, uuid.UUID) { return h.Person(identity.RoleAdmin) }

// Channel creates a channel as the caller of ctx.
func (h *Harness) Channel(ctx context.Context, name string, kind chat.Kind) chat.ChannelView {
	h.T.Helper()
	c, err := h.Parts.CreateChannel(ctx, channels.NewChannel{Name: name, Kind: kind})
	if err != nil {
		h.T.Fatalf("create %s: %v", name, err)
	}
	return c
}

// Webhook creates a webhook in the channel as the caller of ctx.
func (h *Harness) Webhook(ctx context.Context, channelID uuid.UUID, in integrations.NewWebhook) integrations.Issued {
	h.T.Helper()
	w, err := h.Webhooks.CreateWebhook(ctx, channelID, in)
	if err != nil {
		h.T.Fatalf("create webhook: %v", err)
	}
	return w
}

// Post posts text in the channel as the caller of ctx.
func (h *Harness) Post(ctx context.Context, channelID uuid.UUID, text string) chat.MessageView {
	h.T.Helper()
	m, err := h.Parts.Post(ctx, channelID, chat.NewMessage{Markdown: text})
	if err != nil {
		h.T.Fatalf("post: %v", err)
	}
	return m
}

// Posted runs what the outbox relay does for a new message.
// posted hands m to the service as its message.posted job does.
func (h *Harness) Posted(m chat.MessageView) {
	h.T.Helper()
	h.Heard(chat.MessagePosted, chat.Event{ChannelID: m.ChannelID, MessageID: m.ID})
}

// Heard runs the service's job for a core event.
func (h *Harness) Heard(t chat.EventType, e chat.Event) {
	h.T.Helper()
	e.Type, e.Topic = t, chat.ChannelTopic(e.ChannelID)
	payload, err := e.Payload()
	if err != nil {
		h.T.Fatal(err)
	}
	if err := h.Webhooks.Hears()[module.CoreEvent(t)](h.T.Context(), payload); err != nil {
		h.T.Fatalf("message posted: %v", err)
	}
}

// DeliverDue delivers what is due and returns how many.
func (h *Harness) DeliverDue() int {
	h.T.Helper()
	n, err := h.Webhooks.DeliverDue(h.T.Context())
	if err != nil {
		h.T.Fatalf("deliver: %v", err)
	}
	return n
}

// Messages are the newest messages of the channel as the caller of ctx reads them.
func (h *Harness) Messages(ctx context.Context, channelID uuid.UUID) []chat.MessageView {
	h.T.Helper()
	page, err := h.Parts.Messages(ctx, channelID, uuid.UUID{}, 50)
	if err != nil {
		h.T.Fatal(err)
	}
	return page.Items
}

// Receive posts through an incoming webhook as its endpoint does: the
// token verified first, then the message.
func (h *Harness) Receive(ctx context.Context, id uuid.UUID, token string, in webhooks.IncomingMessage) (chat.MessageView, error) {
	if err := h.Webhooks.VerifyToken(ctx, id, token); err != nil {
		return chat.MessageView{}, err
	}
	return h.Webhooks.Receive(ctx, id, in)
}

// ServiceAccount is an enabled service account that owner owns, or the
// workspace's for a nil owner, and its id.
func (h *Harness) ServiceAccount(owner *uuid.UUID) uuid.UUID {
	id := uuid.NewV7()
	h.Accounts[id] = true
	h.ServiceAccounts[id] = identity.User{ID: id, Kind: identity.KindService, DisplayName: "Grok", Role: identity.RoleMember, OwnerID: owner}
	return id
}

// kinds is the harness's accounts as the chat sees them: its service
// accounts and assistants by their kind, so a message says who wrote it
// as the server's would; everyone else is a person.
type kinds struct {
	chattest.Accounts
	h *Harness
}

func (k kinds) Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	out, err := k.h.Accounts.Kinds(ctx, ids)
	for id := range out {
		if _, ok := k.h.ServiceAccounts[id]; ok {
			out[id] = identity.KindService
		}
		if k.h.Assistants[id] {
			out[id] = identity.KindAssistant
		}
	}
	return out, err
}

// MarkCopied marks the webhook or command id copied as it is now, as the
// upgrade's copy does once its workflow is stored.
func (h *Harness) MarkCopied(id uuid.UUID) error {
	i, err := h.Store.IntegrationByID(context.Background(), id)
	if err != nil {
		return err
	}
	return h.Service.MarkCopiedAsRead(context.Background(), i)
}
