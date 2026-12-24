// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Harness is the documents service on the real chat service and in-memory
// stores.
type Harness struct {
	*chattest.Stack
	Store   *Store
	Service *documents.Service
	// Records is chat's part that answers for the legal holds (Stack.Holds)
	// and removes threads.
	Records *records.Service
	// Agents are the accounts that are no people.
	Agents map[uuid.UUID]bool
	// Limiter counts the commits; it lets every one pass until Left is 0.
	Limiter *Limiter
	// BeforeStoring, when set, runs once a commit is worked out and before
	// it is stored, where another's may come first.
	BeforeStoring func()
}

type (
	core  = chat.Service
	posts = messages.Service
	tells = presence.Service
	rooms = channels.Service
	// chats is the core with the parts that post and tell.
	chats struct {
		*core
		*posts
		*tells
		*rooms
	}
)

// Limiter is a documents.Limiter with Left commits left, or without a
// limit while Left is negative.
type Limiter struct{ Left int }

// Allow implements documents.Limiter.
func (l *Limiter) Allow(context.Context, string) (bool, time.Duration, error) {
	if l.Left == 0 {
		return false, time.Minute, nil
	}
	l.Left--
	return true, 0, nil
}

// Kinds implements documents.Accounts.
func (h *Harness) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	out := map[uuid.UUID]identity.Kind{}
	for _, id := range ids {
		out[id] = identity.KindPerson
		if h.Agents[id] {
			out[id] = identity.KindAssistant
		}
	}
	return out, nil
}

// PrincipalOf implements documents.Accounts.
func (h *Harness) PrincipalOf(_ context.Context, userID, _ uuid.UUID) (identity.Principal, error) {
	return identity.Principal{UserID: userID, Role: identity.RoleMember}, nil
}

// NewHarness builds the harness with opts after its own.
func NewHarness(t *testing.T, opts ...documents.Option) *Harness {
	h := &Harness{Stack: chattest.NewStack(t), Store: NewStore(), Agents: map[uuid.UUID]bool{}, Limiter: &Limiter{Left: -1}}
	clock := func() time.Time {
		if before := h.BeforeStoring; before != nil {
			h.BeforeStoring = nil
			before()
		}
		return h.Now
	}
	live := presence.New(h.Stack.Service, h.Stack.Store, presence.WithLive(h.Presence, h.Live))
	h.Records = records.New(h.Stack.Service, h.Stack.Store)
	h.Service = documents.NewService(h.Store, chats{h.Stack.Service, h.Messages, live, h.Channels}, h, h.Audit,
		append([]documents.Option{documents.WithClock(clock), documents.WithLimiter(h.Limiter), documents.WithRecords(h.Records)}, opts...)...)
	h.Stack.Service.SetAttached(h.Service)
	return h
}

// Joined adds the account to the channel as ctx.
func (h *Harness) Joined(ctx context.Context, channelID, person uuid.UUID) {
	h.T.Helper()
	if _, err := h.Channels.AddMember(ctx, channelID, person); err != nil {
		h.T.Fatalf("add member: %v", err)
	}
}

// Document creates a document as ctx.
func (h *Harness) Document(ctx context.Context, channelID uuid.UUID, title string) documents.Text {
	h.T.Helper()
	d, err := h.Service.Create(ctx, channelID, title)
	if err != nil {
		h.T.Fatalf("create %s: %v", title, err)
	}
	return d
}

// Typing is a commit that writes text at the start of a document's first
// paragraph, made at version.
func Typing(version int, text string) documents.NewCommit {
	step := fmt.Sprintf(`[{"stepType":"replace","from":1,"to":1,"slice":{"content":[{"type":"text","text":%q}]}}]`, text)
	return documents.NewCommit{Version: version, Ref: uuid.NewV7(), Schema: documents.SchemaVersion, Steps: jsontext.Value(step)}
}

// Send sends a commit as ctx.
func (h *Harness) Send(ctx context.Context, id uuid.UUID, c documents.NewCommit) documents.Commit {
	h.T.Helper()
	out, err := h.Service.Send(ctx, id, c)
	if err != nil {
		h.T.Fatalf("send: %v", err)
	}
	return out
}

// Stored checks that every comment of a document is stored at version.
func (h *Harness) Stored(id uuid.UUID, version int) {
	h.T.Helper()
	all, err := h.Store.Comments(h.T.Context(), id)
	if err != nil {
		h.T.Fatal(err)
	}
	for _, c := range all {
		if c.Version != version {
			h.T.Errorf("a comment is stored at version %d, want %d", c.Version, version)
		}
	}
}
