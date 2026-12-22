// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules_test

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
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
)

// accounts tells assistants from people and which are enabled, for chat
// and the rules alike.
type accounts struct {
	chattest.Accounts
	kinds memorytest.Accounts
}

func (a accounts) Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	return a.kinds.Kinds(ctx, ids)
}

// harness is the rules on the real chat, memory and reminders services, on
// in-memory stores and one clock.
type harness struct {
	t         *testing.T
	accounts  accounts
	chatStore *chattest.Store
	chats     *chat.Service
	chatParts chattest.Chats
	remind    *reminders.Service
	memories  *memory.Service
	parts     memorytest.Parts
	store     *assistanttest.EventRules
	jobs      []chat.AnswerJob
	service   *rules.Service
	now       time.Time
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)}
	clock := func() time.Time { return h.now }
	h.accounts = accounts{chattest.Accounts{}, memorytest.NewAccounts()}
	h.chatStore = chattest.NewStore()
	h.chats = chat.NewService(h.chatStore, h.accounts, membackend.New(), chat.WithClock(clock))
	h.chatParts = chattest.WithParts(h.chats, h.chatStore)
	h.remind = reminders.NewService(reminderstest.NewStore(clock), h.chatParts, h.accounts.kinds.Accounts, reminders.WithClock(clock))
	h.memories = memory.NewService(memorytest.NewStore(), h.chatParts, h.accounts.kinds, h.remind, memory.WithClock(clock),
		memory.WithHolds(records.New(h.chats, h.chatStore).HeldAmong))
	h.parts = memorytest.PartsOf(h.memories)
	h.store = assistanttest.NewEventRules()
	h.service = rules.NewService(rules.Ports{
		Store: h.store, Chat: h.chatParts, Accounts: h.accounts, Record: h.memories, Reminders: h.remind,
		Now: clock,
	}, 2)
	return h
}

// person returns the context of a new enabled person.
func (h *harness) person(role identity.Role) (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	h.accounts.kinds.Enabled[id] = true
	h.accounts.Accounts[id] = true
	return identity.WithPrincipal(h.t.Context(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()}), id
}

// assistant adds an enabled organization's assistant and returns its
// context.
func (h *harness) assistant() (context.Context, uuid.UUID) {
	ctx, id := h.person(identity.RoleMember)
	h.accounts.kinds.Assistants[id] = uuid.UUID{}
	return ctx, id
}

// world is a private channel its owner made, with a member and an
// assistant in it.
type world struct {
	owner, member context.Context
	ownerID       uuid.UUID
	memberID      uuid.UUID
	bot           context.Context
	botID         uuid.UUID
	channel       chat.ChannelView
}

func (h *harness) world() world {
	h.t.Helper()
	var w world
	w.owner, w.ownerID = h.person(identity.RoleMember)
	w.member, w.memberID = h.person(identity.RoleMember)
	w.bot, w.botID = h.assistant()
	c, err := h.chatParts.CreateChannel(w.owner, channels.NewChannel{Name: "incidents", Kind: chat.KindPrivate})
	if err != nil {
		h.t.Fatal(err)
	}
	for _, id := range []uuid.UUID{w.memberID, w.botID} {
		if _, err := h.chatParts.AddMember(w.owner, c.ID, id); err != nil {
			h.t.Fatal(err)
		}
	}
	w.channel = c
	return w
}

// create stores r as release 0.4.9 created it for the caller of ctx: no
// operation sets a rule since 0.5.0, but one the upgrade has not copied
// yet still fires (ADR 0037).
func (h *harness) create(ctx context.Context, r rules.Rule) rules.Rule {
	h.t.Helper()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	r.ID, r.CreatedBy, r.CreatedAt, r.UpdatedAt = uuid.NewV7(), p.UserID, h.now, h.now
	if r.Words == nil {
		r.Words = []string{}
	}
	if err := h.store.InsertRule(ctx, r, rules.MaxPerChannel, assistant.Event{}); err != nil {
		h.t.Fatalf("create rule: %v", err)
	}
	return r
}

// rulesOf are the rules of the channel, oldest first.
func (h *harness) rulesOf(channelID uuid.UUID) []rules.Rule {
	h.t.Helper()
	list, err := h.store.VisitorRules(h.t.Context(), uuid.NewV7(), []uuid.UUID{channelID})
	if err != nil {
		h.t.Fatal(err)
	}
	return list
}

func (h *harness) post(ctx context.Context, channelID uuid.UUID, text string) chat.MessageView {
	h.t.Helper()
	m, err := h.chatParts.Post(ctx, channelID, chat.NewMessage{Markdown: text})
	if err != nil {
		h.t.Fatalf("post: %v", err)
	}
	return m
}

// posted hands a new message to the rules, as the relay does.
func (h *harness) posted(m chat.MessageView) {
	h.t.Helper()
	if err := h.service.MessagePosted(h.t.Context(), m.ChannelID, m.ID); err != nil {
		h.t.Fatalf("message posted: %v", err)
	}
}

// ruleJobs are the answer jobs event rules opened so far.
func (h *harness) ruleJobs() []chat.AnswerJob {
	h.jobs = append(h.jobs, h.chatStore.Jobs()...)
	var out []chat.AnswerJob
	for _, j := range h.jobs {
		if j.Asked == chat.AskedByEventRule {
			out = append(out, j)
		}
	}
	return out
}
