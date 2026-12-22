// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/relayed"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/egress/egresstest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/sharestest"
)

// harness is one workspace: the service on fakes, chat in memory, its
// outside calls through a fake sender.
type harness struct {
	t        *testing.T
	store    *sharestest.Store
	accounts chattest.Accounts
	chats    chats
	// records expire the harness's messages.
	records *records.Service
	sender  *egresstest.Sender
	people  sharestest.People
	authors sharestest.Authors
	// rules is the workspace, whose link previews a test turns off.
	rules *workspace
	// chatStore is chat's store, which a test makes a message an answer in.
	chatStore *chattest.Store
	service   *shares.Service
	// ports are what service works on, which with changes.
	ports shares.Ports
	// answers is what its endpoint answers an event it took with; nil
	// is v0.1's 204 without a body.
	answers []byte
	now     time.Time
}

// newHarnessAt is a workspace of that name at that address; limiter, when
// set, bounds the events each share receives.
func newHarnessAt(t *testing.T, publicURL, name string, limiter shares.Limiter) *harness {
	h := &harness{
		t: t, store: sharestest.NewStore(), accounts: chattest.Accounts{}, sender: &egresstest.Sender{}, people: sharestest.People{}, authors: sharestest.Authors{},
		answers: []byte(`{"protocolVersion":1}`), now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC),
	}
	clock := func() time.Time { return h.now }
	h.rules, h.chatStore = &workspace{name: name}, chattest.NewStore()
	chatStore := h.chatStore
	core := chat.NewService(chatStore, h.accounts, membackend.New(), chat.WithClock(clock), chat.WithAuthors(h.authors))
	h.chats = chats{core, relayed.New(core, chatStore), channels.New(core, chatStore), history.New(core, chatStore), messages.New(core, chatStore)}
	h.records = records.New(core, chatStore)
	kek, err := kekstatic.NewKEK("test", bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte(name[:1]), egress.MinKeyLength)
	h.ports = shares.Ports{
		Store: h.store, Chat: h.chats, Bodies: h.chats, People: h.people, Authors: h.authors, Groups: h.people, Workspace: h.rules,
		Accounts: identitytest.IntegrationAccounts{
			Created: func(u identity.User) { h.accounts[u.ID] = true }, Disabled: func(id uuid.UUID) { h.accounts[id] = false },
		},
		Sender: h.sender, Sealer: envelope.NewBox(kek, "shares"), SecretOf: func(salt []byte) string { return egress.SecretOf(key, salt) },
		Limiter: limiter, PublicURL: publicURL, Now: clock,
	}
	h.service = shares.NewService(h.ports)
	return h
}

// with is the service on h's ports as change leaves them.
func (h *harness) with(change func(*shares.Ports)) *shares.Service {
	p := h.ports
	change(&p)
	return shares.NewService(p)
}

// lastEvent is the last event h sent.
func (h *harness) lastEvent(t *testing.T) sentEvent {
	t.Helper()
	sent := h.sender.Requests()
	if len(sent) == 0 {
		t.Fatal("nothing was sent")
	}
	var env struct {
		Event string `json:"event"`
	}
	if err := json.Unmarshal(sent[len(sent)-1].Body, &env); err != nil {
		t.Fatal(err)
	}
	var ev sentEvent
	if err := json.Unmarshal([]byte(env.Event), &ev); err != nil {
		t.Fatal(err)
	}
	return ev
}

// sentEvent is an event on the wire, as far as the tests look at it.
type sentEvent struct {
	Message struct {
		ThreadRootID uuid.UUID `json:"threadRootId"`
	} `json:"message"`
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

func (h *harness) post(ctx context.Context, channelID uuid.UUID, text string) chat.MessageView {
	h.t.Helper()
	m, err := h.chats.Post(ctx, channelID, chat.NewMessage{Markdown: text})
	if err != nil {
		h.t.Fatalf("post: %v", err)
	}
	return m
}

func (h *harness) messages(ctx context.Context, channelID uuid.UUID) []chat.MessageView {
	h.t.Helper()
	page, err := h.chats.Messages(ctx, channelID, uuid.UUID{}, 50)
	if err != nil {
		h.t.Fatal(err)
	}
	return page.Items
}

// countingLimiter allows left actions, then none.
type countingLimiter struct{ left int }

func (l *countingLimiter) Allow(context.Context, string) (bool, time.Duration, error) {
	l.left--
	return l.left >= 0, time.Second, nil
}

// receive hands an event to the service as its endpoint does: verified
// first, then applied.
func receive(ctx context.Context, s *shares.Service, shareID uuid.UUID, event, timestamp, signature string) error {
	if err := s.VerifyShareEvent(ctx, shareID, event, timestamp, signature); err != nil {
		return err
	}
	return s.ReceiveShareEvent(ctx, shareID, event)
}

// connect is the other side connecting as the endpoint lets it: the code
// verified first.
func connect(ctx context.Context, s *shares.Service, in shares.ShareConnect) (shares.ShareConnected, error) {
	if err := s.VerifyCode(ctx, in.Code); err != nil {
		return shares.ShareConnected{}, err
	}
	return s.ConnectShare(ctx, in)
}

// chat's core and parts under names of their own, so chats can embed
// them side by side.
type (
	chatCore     = chat.Service
	relayedPart  = relayed.Service
	channelsPart = channels.Service
	historyPart  = history.Service
	messagesPart = messages.Service
)

// chats is chat's core with its relayed copies, channels and history, as
// the module's wire hands them.
type chats struct {
	*chatCore
	*relayedPart
	*channelsPart
	*historyPart
	*messagesPart
}

// workspace is sharestest.Workspace with link previews a test turns off.
type workspace struct {
	name        string
	previewsOff bool
}

func (w *workspace) Workspace(ctx context.Context) (identity.Workspace, error) {
	v, err := sharestest.Workspace(w.name).Workspace(ctx)
	v.LinkPreviews = !w.previewsOff
	return v, err
}
