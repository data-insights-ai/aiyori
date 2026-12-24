// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/notes"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/record"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// kinds answers chat which accounts are assistants.
type kinds struct {
	chattest.Accounts
	accounts Accounts
}

func (k kinds) Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	return k.accounts.Kinds(ctx, ids)
}

// Parts are the record and the notes on a memory service, as the wire
// builds them: the facade answers the record's calls with Record.
type Parts struct {
	Record *record.Service
	Notes  *notes.Service
}

// PartsOf builds the parts on s and hands the record to its facade.
func PartsOf(s *memory.Service) Parts {
	p := Parts{Record: record.NewService(s), Notes: notes.NewService(s)}
	s.Use(p.Record)
	return p
}

// Harness is the memory service and its parts on the real chat and
// reminders services, all on in-memory stores and one fake clock.
type Harness struct {
	Parts
	T     *testing.T
	Store *Store
	Chats *chat.Service
	// ChatParts is the core with the parts the ports span.
	ChatParts    chattest.Chats
	ChatStore    *chattest.Store
	ChatAccounts chattest.Accounts
	Accounts     Accounts
	Reminders    *reminders.Service
	Service      *memory.Service
	// Holds are the legal holds chat keeps, which the service asks.
	Holds *chattest.HeldNow
	// Records is chat's part that answers what they cover.
	Records *records.Service
	Now     time.Time
}

// NewHarness builds the harness.
func NewHarness(t *testing.T) *Harness {
	h := &Harness{T: t, Accounts: NewAccounts(), Now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)}
	clock := func() time.Time { return h.Now }
	h.Store, h.ChatAccounts = NewStore(), chattest.Accounts{}
	chatStore := chattest.NewStore()
	h.Chats = chat.NewService(chatStore, kinds{h.ChatAccounts, h.Accounts}, membackend.New(), chat.WithClock(clock))
	h.ChatParts, h.ChatStore = chattest.WithParts(h.Chats, chatStore), chatStore
	h.Holds = &chattest.HeldNow{}
	h.Chats.SetHolds(h.Holds)
	h.Records = records.New(h.Chats, chatStore)
	h.Reminders = reminders.NewService(reminderstest.NewStore(clock), h.ChatParts, h.Accounts.Accounts, reminders.WithClock(clock))
	h.Service = memory.NewService(h.Store, h.ChatParts, h.Accounts, h.Reminders, memory.WithClock(clock),
		memory.WithHolds(h.Records))
	h.Parts = PartsOf(h.Service)
	return h
}

// Person returns the context of a new enabled person.
func (h *Harness) Person() (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	h.Accounts.Enabled[id] = true
	h.ChatAccounts[id] = true
	return identity.WithPrincipal(h.T.Context(), identity.Principal{UserID: id, Role: identity.RoleMember, SessionID: uuid.NewV7()}), id
}

// Assistant adds an enabled assistant owned by owner (zero for the
// organization's) and returns its context.
func (h *Harness) Assistant(owner uuid.UUID) (context.Context, uuid.UUID) {
	ctx, id := h.Person()
	h.Accounts.Assistants[id] = owner
	return ctx, id
}

// Integration adds an enabled service account (an incoming webhook's, a
// workflow's) and returns its context.
func (h *Harness) Integration() (context.Context, uuid.UUID) {
	ctx, id := h.Person()
	h.Accounts.Services[id] = true
	return ctx, id
}

// Channel creates a private channel as ctx with members in it.
func (h *Harness) Channel(ctx context.Context, name string, members ...uuid.UUID) chat.ChannelView {
	h.T.Helper()
	c, err := h.ChatParts.CreateChannel(ctx, channels.NewChannel{Name: name, Kind: chat.KindPrivate})
	if err != nil {
		h.T.Fatalf("create %s: %v", name, err)
	}
	for _, id := range members {
		if _, err := h.ChatParts.AddMember(ctx, c.ID, id); err != nil {
			h.T.Fatalf("add member: %v", err)
		}
	}
	return c
}

// Post posts text in the channel as ctx.
func (h *Harness) Post(ctx context.Context, channelID uuid.UUID, text string) chat.MessageView {
	h.T.Helper()
	m, err := h.ChatParts.Post(ctx, channelID, chat.NewMessage{Markdown: text})
	if err != nil {
		h.T.Fatalf("post: %v", err)
	}
	return m
}

// Propose has ctx propose one entry and returns it.
func (h *Harness) Propose(ctx context.Context, channelID uuid.UUID, n memory.NewEntry) memory.Entry {
	h.T.Helper()
	out, err := h.Record.Propose(ctx, memory.Proposal{ChannelID: channelID, Entries: []memory.NewEntry{n}})
	if err != nil {
		h.T.Fatalf("propose: %v", err)
	}
	return out[0]
}

// Requests are the notification requests committed for a source.
func (h *Harness) Requests(source notify.Source) []notify.Request {
	var out []notify.Request
	for _, m := range h.Store.Notices() {
		if r, ok := m.(notify.Request); ok && r.Recipients[0].Source == source {
			out = append(out, r)
		}
	}
	return out
}

// Gone are the notification requests marked read.
func (h *Harness) Gone() []notify.Gone {
	var out []notify.Gone
	for _, m := range h.Store.Notices() {
		if g, ok := m.(notify.Gone); ok {
			out = append(out, g)
		}
	}
	return out
}
