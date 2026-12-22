// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/presence/presencetest"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The core's and parts' services under names of their own, so Chats can
// embed them side by side.
type (
	core         = chat.Service
	filesPart    = files.Service
	answersPart  = answers.Service
	formsPart    = forms.Service
	wakePart     = wake.Service
	channelsPart = channels.Service
	historyPart  = history.Service
	messagesPart = messages.Service
	pollsPart    = polls.Service
)

// Chats is chat's core with the parts a module's port spans, on one
// store, as the modules' wiring hands them; for the modules' tests.
type Chats struct {
	*core
	*filesPart
	*answersPart
	*formsPart
	*wakePart
	*channelsPart
	*historyPart
	*messagesPart
	*pollsPart
}

// PartsStore is a store the parts of Chats run on: this package's or
// chat's postgres store.
type PartsStore interface {
	files.Store
	answers.Store
	forms.Store
	channels.Store
	history.Store
	polls.Store
}

// WithParts is core with its parts on store.
func WithParts(c *chat.Service, store PartsStore) Chats {
	uploads := files.New(c, store)
	return Chats{
		c, uploads, answers.New(c, store, uploads), forms.New(c, store), wake.New(c, store),
		channels.New(c, store), history.New(c, store), messages.New(c, store), polls.New(c, store),
	}
}

// Core is the core the parts are on.
func (c Chats) Core() *chat.Service { return c.core }

// Stack is the chat core on fakes with a clock the test moves, which the
// tests of chat's parts (internal/chat/<part>) build their part on: the
// one Store implements the parts' ports too.
type Stack struct {
	T        *testing.T
	Store    *Store
	Accounts Accounts
	// Guests are the accounts Person made guests.
	Guests map[uuid.UUID]bool
	Blobs  *membackend.Backend
	// Presence and Live are the fakes presence is built on
	// (presence.WithLive).
	Presence *presencetest.Live
	Live     *presencetest.Publisher
	Service  *chat.Service
	// Files, Channels, History, Changes, Messages and Reading are the parts Upload,
	// Channel, Post and the tests that read a conversation back use.
	Files    *files.Service
	Channels *channels.Service
	History  *history.Service
	Changes  *changes.Service
	Messages *messages.Service
	Reading  *reading.Service
	Audit    *audittest.Recorder
	// Holds are the legal holds in force, which the core reads (SetHolds).
	Holds *HeldNow
	// Invocations are the invocations module's fake, which the core asks
	// (SetInvocations).
	Invocations *Invocations
	Now         time.Time
}

// HeldNow is a chat.Holds whose holds a test sets.
type HeldNow struct{ Now chat.Held }

// Held implements chat.Holds.
func (h *HeldNow) Held(context.Context) (chat.Held, error) { return h.Now, nil }

// NewStack builds the core with opts after the stack's own.
func NewStack(t *testing.T, opts ...chat.Option) *Stack {
	s := &Stack{T: t, Store: NewStore(), Accounts: Accounts{}, Guests: map[uuid.UUID]bool{}, Blobs: membackend.New(), Audit: &audittest.Recorder{},
		Now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	clock := func() time.Time { return s.Now }
	s.Store.SetClock(clock)
	s.Presence, s.Live = presencetest.NewLive(clock), &presencetest.Publisher{}
	s.Service = chat.NewService(s.Store, WithGuests{Accounts: s.Accounts, Of: s.Guests}, s.Blobs,
		append([]chat.Option{chat.WithClock(clock), chat.WithAudit(s.Audit)}, opts...)...)
	s.Holds = &HeldNow{}
	s.Service.SetHolds(s.Holds)
	s.Invocations = &Invocations{}
	s.Service.SetInvocations(s.Invocations)
	s.Files = files.New(s.Service, s.Store)
	s.Channels = channels.New(s.Service, s.Store)
	s.History = history.New(s.Service, s.Store)
	s.Changes = changes.New(s.Service, s.Store)
	s.Messages = messages.New(s.Service, s.Store)
	s.Reading = reading.New(s.Service, s.Store)
	return s
}

// Kernel is the core's kernel, which a part is built on.
func (s *Stack) Kernel() chat.Kernel { return s.Service.Kernel() }

// Person returns the context of a new enabled account with role.
func (s *Stack) Person(role identity.Role) (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	s.Accounts[id] = true
	s.Guests[id] = role == identity.RoleGuest
	return identity.WithPrincipal(s.T.Context(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()}), id
}

// Member returns the context of a new member.
func (s *Stack) Member() (context.Context, uuid.UUID) { return s.Person(identity.RoleMember) }

// Channel creates a channel as ctx.
func (s *Stack) Channel(ctx context.Context, name string, kind chat.Kind) chat.ChannelView {
	s.T.Helper()
	c, err := s.Channels.CreateChannel(ctx, channels.NewChannel{Name: name, Kind: kind})
	if err != nil {
		s.T.Fatalf("create %s: %v", name, err)
	}
	return c
}

// Post posts text in a channel as ctx.
func (s *Stack) Post(ctx context.Context, channelID uuid.UUID, text string) chat.MessageView {
	s.T.Helper()
	m, err := s.Messages.Post(ctx, channelID, chat.NewMessage{Markdown: text})
	if err != nil {
		s.T.Fatalf("post: %v", err)
	}
	return m
}

// Reply replies to root as ctx, alsoInChannel or only in the thread.
func (s *Stack) Reply(ctx context.Context, root chat.MessageView, text string, alsoInChannel bool) chat.MessageView {
	s.T.Helper()
	m, err := s.Messages.Post(ctx, root.ChannelID, chat.NewMessage{Markdown: text, ThreadRootID: root.ID, AlsoInChannel: alsoInChannel})
	if err != nil {
		s.T.Fatalf("reply: %v", err)
	}
	return m
}

// Topics lists the events as "type topic", in order.
func Topics(events []chat.Event) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = string(e.Type) + " " + e.Topic
	}
	return out
}

// Upload uploads a text file named name to a channel as ctx.
func (s *Stack) Upload(ctx context.Context, channelID uuid.UUID, name, content string) chat.Attachment {
	s.T.Helper()
	a, err := s.Files.Upload(ctx, channelID, chat.Upload{Name: name, ContentType: "text/plain; charset=utf-8", Body: strings.NewReader(content)})
	if err != nil {
		s.T.Fatalf("upload %s: %v", name, err)
	}
	return a
}

// NewFiles is the files part on a core of its own on blobs, with an empty
// store and no accounts: for modules that keep files beside chat's
// (custom emoji) and share its transfer slots.
func NewFiles(blobs chat.BlobStore) *files.Service {
	store := NewStore()
	return files.New(chat.NewService(store, Accounts{}, blobs), store)
}

// LimitedKey is the context of a key of the account in ctx that reaches
// only channels.
func LimitedKey(ctx context.Context, channels ...uuid.UUID) context.Context {
	p, _ := identity.PrincipalFrom(ctx)
	return identity.WithPrincipal(ctx, identity.Principal{
		UserID: p.UserID, Role: p.Role, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeChatRead, identity.ScopeChatWrite}, Channels: channels,
	})
}

// Mention is the token that mentions the account id in a message.
func Mention(id uuid.UUID) string { return "<@" + id.String() + ">" }

// CountEvents is how many of events are of type t.
func CountEvents(events []chat.Event, t chat.EventType) int {
	n := 0
	for _, e := range events {
		if e.Type == t {
			n++
		}
	}
	return n
}

// Texts are the texts of the messages that are no system messages, in
// order.
func Texts(items []chat.MessageView) []string {
	out := make([]string, 0, len(items))
	for _, m := range items {
		if m.System == nil {
			out = append(out, m.Markdown)
		}
	}
	return out
}

// OnLock runs fn in the transaction of every write that holds its
// channel (Store.ChannelForKeyShare, ChannelForUpdate), before it reads it: a change that
// commits after the write's checks outside it.
func (s *Store) OnLock(fn func(tx chat.Store, channelID uuid.UUID)) {
	defer s.lock()()
	s.data.onLock = fn
}

// RemoveOnWrite is Store.RemoveOnWrite.
func (s *Stack) RemoveOnWrite(channelID, userID uuid.UUID) {
	s.Store.RemoveOnWrite(s.T, channelID, userID)
}

// RemoveOnWrite removes userID from the channel as the next write there
// holds it (Store.OnLock): a removal that commits after the write's
// checks outside its transaction, which the write must still see.
func (s *Store) RemoveOnWrite(t testing.TB, channelID, userID uuid.UUID) {
	s.OnLock(func(tx chat.Store, id uuid.UUID) {
		if id != channelID {
			return
		}
		if err := tx.(*Store).DeleteMembers(t.Context(), channelID, []uuid.UUID{userID}); err != nil && !errors.Is(err, chat.ErrNotFound) {
			t.Error(err)
		}
	})
}

// Announced creates the announcement channel "news" of a new owner with a
// new reader in it, whose readers react and reply as readers says.
func (s *Stack) Announced(readers chat.Posting) (owner, reader context.Context, c chat.ChannelView) {
	s.T.Helper()
	owner, _ = s.Member()
	reader, readerID := s.Member()
	c = s.Channel(owner, "news", chat.KindPrivate)
	if _, err := s.Channels.AddMember(owner, c.ID, readerID); err != nil {
		s.T.Fatal(err)
	}
	c, err := s.Channels.UpdateChannel(owner, c.ID, channels.ChannelChange{
		PostingMode: new(chat.PostingAnnouncement), ReaderReactions: new(readers.ReaderReactions), ReaderReplies: new(readers.ReaderReplies),
	})
	if err != nil {
		s.T.Fatalf("announcement: %v", err)
	}
	return owner, reader, c
}

// Workspace is a fake of chat.Workspace whose rules a test changes.
type Workspace struct{ W identity.Workspace }

// Workspace implements chat.Workspace.
func (w *Workspace) Workspace(context.Context) (identity.Workspace, error) { return w.W, nil }

// OpenWorkspace is a workspace where everyone creates channels and the
// files per message follow chat's defaults; notifyAll is how many members
// a channel has at most that its members may notify at once.
func OpenWorkspace(notifyAll int) *Workspace {
	return &Workspace{W: identity.Workspace{
		TimeZone: "UTC", ChannelCreation: identity.WhoEveryone, NotifyAllMembers: notifyAll,
		MaxUploadSize: chat.MaxAttachmentSize, MaxAttachments: chat.MaxAttachments,
	}}
}
