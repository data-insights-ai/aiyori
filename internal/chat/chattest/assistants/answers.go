// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistants

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/observing"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Answers is chat with Ada, Bob, an assistant (Bot) member of #general
// (public) and of #design (private), and one (Other) in neither: the
// core and the parts that answer, on one store; for the tests of
// assistants' answers in chat and its parts.
type Answers struct {
	Store     *chattest.Store
	Service   *chat.Service
	Writing   *answers.Service
	Observing *observing.Service
	Forms     *forms.Service
	Wakes     *wake.Service
	Channels  *channels.Service
	History   *history.Service
	Messages  *messages.Service
	Ada, Bob  context.Context
	AdaID     uuid.UUID
	BobID     uuid.UUID
	Bot       uuid.UUID
	Other     uuid.UUID
	General   uuid.UUID
	Design    uuid.UUID
	// As is the context of a member.
	As       func(uuid.UUID) context.Context
	Accounts AssistantAccounts
	// Invocations are the invocations module's fake (SetInvocations).
	Invocations *chattest.Invocations
}

// NewAnswers is Answers with the core's opts, its events drained.
func NewAnswers(t *testing.T, opts ...chat.Option) *Answers {
	t.Helper()
	ada, bob, bot, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	accounts := AssistantAccounts{
		Accounts:   chattest.Accounts{ada: true, bob: true, bot: true, other: true},
		Assistants: map[uuid.UUID]bool{bot: true, other: true},
		Owners:     map[uuid.UUID]uuid.UUID{},
		Services:   map[uuid.UUID]bool{},
		GuestIDs:   map[uuid.UUID]bool{},
	}
	store := chattest.NewStore()
	service := chat.NewService(store, accounts, membackend.New(), opts...)
	invocations := &chattest.Invocations{}
	service.SetInvocations(invocations)
	rooms := channels.New(service, store)
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	general, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	design, err := rooms.CreateChannel(as(ada), channels.NewChannel{Name: "design", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	for _, add := range []struct{ channel, member uuid.UUID }{{general.ID, bot}, {general.ID, bob}, {design.ID, bot}} {
		if _, err := rooms.AddMember(as(ada), add.channel, add.member); err != nil {
			t.Fatal(err)
		}
	}
	store.Events()
	return &Answers{
		Store: store, Service: service, Writing: answers.New(service, store, files.New(service, store)),
		Observing: observing.New(service, store), Forms: forms.New(service, store), Wakes: wake.New(service, store), Channels: rooms,
		History: history.New(service, store), Messages: messages.New(service, store),
		Ada: as(ada), Bob: as(bob), AdaID: ada, BobID: bob, Bot: bot, Other: other,
		General: general.ID, Design: design.ID, As: as, Accounts: accounts, Invocations: invocations,
	}
}

// Post posts text as ctx in channelID, in root's thread when it is set.
func (a *Answers) Post(t *testing.T, ctx context.Context, channelID uuid.UUID, text string, root uuid.UUID) chat.MessageView {
	t.Helper()
	m, err := a.Messages.Post(ctx, channelID, chat.NewMessage{Markdown: text, ThreadRootID: root})
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	return m
}

// WorkspaceAdmin is the context of an admin of the workspace in no
// channel.
func (a *Answers) WorkspaceAdmin(t *testing.T) context.Context {
	t.Helper()
	return identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
}

// SetMode sets #general's assistant mode as ctx.
func (a *Answers) SetMode(ctx context.Context, set chat.AssistantSetting) (chat.ChannelView, error) {
	return a.Channels.UpdateChannel(ctx, a.General, channels.ChannelChange{Assistant: &set})
}

// Notices returns who the committed notify requests tell, as
// "recipient source", each request checked against the answer it is of.
func (a *Answers) Notices(t *testing.T, reply uuid.UUID) []string {
	t.Helper()
	var out []string
	for _, m := range a.Store.Notices() {
		r, ok := m.(notify.Request)
		if !ok {
			continue
		}
		for _, rc := range r.Recipients {
			if r.ID != notify.DerivedID(reply, "answered", rc.UserID) || r.ActorID != a.Bot || r.MessageID != reply || len(r.Recipients) != 1 {
				t.Errorf("request %+v is not one person's of the answer", r)
			}
			out = append(out, rc.UserID.String()+" "+string(rc.Source))
		}
	}
	slices.Sort(out)
	return out
}
