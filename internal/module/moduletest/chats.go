// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletest

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// kinds answers chat which accounts are assistants.
type kinds struct {
	chattest.Accounts
	Assistants map[uuid.UUID]bool
}

func (k kinds) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	out := map[uuid.UUID]identity.Kind{}
	for _, id := range ids {
		out[id] = identity.KindPerson
		if k.Assistants[id] {
			out[id] = identity.KindAssistant
		}
	}
	return out, nil
}

// Chats is the real chat service on in-memory stores with identity's
// accounts and one fake clock: what a module that acts for a person later
// (drafts, scheduled messages, reminders, the assistants' tasks) builds
// its test harness on.
type Chats struct {
	T     testing.TB
	Chats *chat.Service
	// Parts is the core with the parts a module's port spans.
	Parts chattest.Chats
	// ChatStore holds the answer jobs chat enqueues; ChatAccounts the
	// accounts chat may add to a conversation.
	ChatStore    *chattest.Store
	ChatAccounts chattest.Accounts
	Accounts     Accounts
	// Assistants are the accounts of kind assistant; the rest are people.
	Assistants map[uuid.UUID]bool
	Now        time.Time
	// NotifyAll is the largest channel whose members may mention it whole.
	NotifyAll *int
}

// rules answers chat the workspace's rules, with the limit for @channel
// and @here the test sets.
type rules struct{ limit *int }

func (r rules) Workspace(context.Context) (identity.Workspace, error) {
	// Encrypted channels are on, so a module's tests may make them.
	return identity.Workspace{
		TimeZone: "UTC", ChannelCreation: identity.WhoEveryone, NotifyAllMembers: *r.limit,
		MaxUploadSize: chat.MaxAttachmentSize, MaxAttachments: chat.MaxAttachments, EncryptedChannels: true,
	}, nil
}

// NewChats builds chat at a Friday morning.
func NewChats(t testing.TB) *Chats {
	h := &Chats{T: t, Accounts: NewAccounts(), Now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	h.Assistants = map[uuid.UUID]bool{}
	h.NotifyAll = new(20)
	h.ChatStore, h.ChatAccounts = chattest.NewStore(), chattest.Accounts{}
	h.Chats = chat.NewService(h.ChatStore, kinds{h.ChatAccounts, h.Assistants}, membackend.New(),
		chat.WithClock(h.Clock), chat.WithWorkspace(rules{h.NotifyAll}))
	h.Parts = chattest.WithParts(h.Chats, h.ChatStore)
	return h
}

// Clock is the harness's time, which the test moves through Now.
func (h *Chats) Clock() time.Time { return h.Now }

// Person returns the context of a new enabled account.
func (h *Chats) Person() (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	h.Accounts.Enabled[id] = true
	h.ChatAccounts[id] = true
	return identity.WithPrincipal(h.T.Context(), identity.Principal{UserID: id, Role: identity.RoleMember, SessionID: uuid.NewV7()}), id
}

// Assistant adds an enabled assistant owned by owner (zero for the
// organization's) and returns its context.
func (h *Chats) Assistant(owner uuid.UUID) (context.Context, uuid.UUID) {
	ctx, id := h.Person()
	h.Assistants[id] = true
	h.Accounts.Assistants[id] = owner
	return ctx, id
}

// ServiceAccount adds an enabled service account of owner's and returns
// it calling with a new key of these scopes.
func (h *Chats) ServiceAccount(owner uuid.UUID, scopes ...string) (context.Context, uuid.UUID) {
	_, id := h.Person()
	h.Accounts.ServiceAccounts[id] = owner
	return h.Key(id, scopes...), id
}

// Join adds the accounts to the channel as the caller of ctx.
func (h *Chats) Join(ctx context.Context, channelID uuid.UUID, ids ...uuid.UUID) {
	h.T.Helper()
	for _, id := range ids {
		h.ChatAccounts[id] = true
		if _, err := h.Parts.AddMember(ctx, channelID, id); err != nil {
			h.T.Fatalf("add member: %v", err)
		}
	}
}

// Key is the account userID calling with a new API key of these scopes.
func (h *Chats) Key(userID uuid.UUID, scopes ...string) context.Context {
	id := uuid.NewV7()
	h.Accounts.Keys[id] = scopes
	return identity.WithPrincipal(h.T.Context(), identity.Principal{UserID: userID, Role: h.Accounts.role(userID), KeyID: id, Scopes: scopes})
}

// Admin adds an enabled admin and returns their browser session.
func (h *Chats) Admin() (context.Context, uuid.UUID) {
	_, id := h.Person()
	h.Accounts.Admins[id] = true
	return identity.WithPrincipal(h.T.Context(), identity.Principal{UserID: id, Role: identity.RoleAdmin, SessionID: uuid.NewV7()}), id
}

// Channel creates a public channel as the caller of ctx.
func (h *Chats) Channel(ctx context.Context, name string) chat.ChannelView {
	h.T.Helper()
	c, err := h.Parts.CreateChannel(ctx, channels.NewChannel{Name: name, Kind: chat.KindPublic})
	if err != nil {
		h.T.Fatalf("create %s: %v", name, err)
	}
	return c
}

// Post posts text in the channel as the caller of ctx.
func (h *Chats) Post(ctx context.Context, channelID uuid.UUID, text string) chat.MessageView {
	h.T.Helper()
	m, err := h.Parts.Post(ctx, channelID, chat.NewMessage{Markdown: text})
	if err != nil {
		h.T.Fatalf("post: %v", err)
	}
	return m
}

// Messages is the text of the channel's messages, system messages
// aside, oldest first.
func (h *Chats) Messages(ctx context.Context, channelID uuid.UUID) []string {
	h.T.Helper()
	page, err := h.Parts.Messages(ctx, channelID, uuid.UUID{}, 100)
	if err != nil {
		h.T.Fatalf("messages: %v", err)
	}
	var out []string
	for _, m := range page.Items {
		if m.System == nil {
			out = append([]string{m.Markdown}, out...)
		}
	}
	return out
}

// Announce makes the channel an announcement channel as its owner ctx,
// whose readers react and reply as readers says.
func (h *Chats) Announce(ctx context.Context, channelID uuid.UUID, readers chat.Posting) {
	h.T.Helper()
	_, err := h.Parts.UpdateChannel(ctx, channelID, channels.ChannelChange{
		PostingMode: new(chat.PostingAnnouncement), ReaderReactions: new(readers.ReaderReactions), ReaderReplies: new(readers.ReaderReplies),
	})
	if err != nil {
		h.T.Fatalf("announce: %v", err)
	}
}
