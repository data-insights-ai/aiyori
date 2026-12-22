// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// pausedInvocations is the module's chat port that stops a post right
// after its Invoke took the rules' lock, until resume closes. With
// closed set it also stops an answer right after its Closed took the
// invocation's and the handle's rows, until release closes.
type pausedInvocations struct {
	invocations.Chat
	invoked, resume  chan struct{}
	closed, release  chan struct{}
	once, closedOnce sync.Once
}

func (p *pausedInvocations) Closed(ctx context.Context, replyID uuid.UUID, a chat.Answer) error {
	err := p.Chat.Closed(ctx, replyID, a)
	if p.closed != nil {
		p.closedOnce.Do(func() { close(p.closed) })
		<-p.release
	}
	return err
}

func (p *pausedInvocations) Invoke(ctx context.Context, in chat.Invoke) (chat.Invoked, error) {
	got, err := p.Chat.Invoke(ctx, in)
	if !in.Member {
		p.once.Do(func() { close(p.invoked) })
		<-p.resume
	}
	return got, err
}

// A channel's grant and a message that mentions the agent there take the
// rules' lock and the channel's head in one order: the post takes the
// rules shared in Invoke and the head when it flushes, so SetPolicy takes
// the rules before it posts its line. Posting the line first held the
// head while it waited for the rules, and the post then waited for the
// head: a deadlock, which PostgreSQL broke by failing one of them.
func TestAGrantAndAMentionInOneChannelNeverDeadlock(t *testing.T) {
	w := mentioning(t)
	posted := make(chan error, 1)
	go func() {
		_, err := w.messages.Post(w.ada, w.channel, chat.NewMessage{Markdown: chattest.Mention(w.agent) + " please look"})
		posted <- err
	}()
	<-w.port.invoked
	granted := make(chan error, 1)
	go func() {
		_, err := w.s.SetPolicy(w.ada, w.channel, w.agent, invocations.Grant{Reach: invocations.ReachThread})
		granted <- err
	}()
	// The grant waits for the post's shared hold of the rules.
	testdb.AwaitLockWait(t, w.pool, 1)
	w.resume()
	if err := <-posted; err != nil {
		t.Errorf("the post: %v", err)
	}
	if err := <-granted; err != nil {
		t.Errorf("the grant: %v", err)
	}
}

// mentionWorld is chat and the module on one test database: Ada's private
// channel and her direct conversation with Bob, and the organization's
// outside agent, opted in with a webhook to agent.example, the
// workspace's switch on; a post that asks the agent stops after its
// Invoke until resume. Admin is an admin's session.
type mentionWorld struct {
	pool       *pgxbackend.Pool
	s          *invocations.Service
	store      *postgres.Store
	messages   *messages.Service
	port       *pausedInvocations
	resume     func()
	ada, admin context.Context
	adaID, bob uuid.UUID
	agent      uuid.UUID
	// owner is the agent's, Bob for a person's (Nobody for the
	// organization's), who opted it in for members; byBob is his session.
	owner           uuid.UUID
	byBob           context.Context
	channel, direct uuid.UUID
}

func mentioning(t *testing.T) mentionWorld {
	t.Helper()
	return mentioningOf(t, false)
}

// mentioningOf is mentioning's world with Bob's agent when persons, the
// organization's otherwise.
func mentioningOf(t *testing.T, persons bool) mentionWorld {
	t.Helper()
	pool, _ := testdb.New(t)
	w := mentionWorld{pool: pool, adaID: uuid.NewV7(), bob: uuid.NewV7(), agent: uuid.NewV7()}
	session := func(id uuid.UUID, role identity.Role) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()})
	}
	w.ada, w.admin, w.byBob = session(w.adaID, identity.RoleMember), session(uuid.NewV7(), identity.RoleAdmin), session(w.bob, identity.RoleMember)
	if persons {
		w.owner = w.bob
	}
	core := testdb.ChatStore(pool)
	chatStore, ok := core.(interface {
		channels.Store
		messages.Store
	})
	if !ok {
		t.Fatalf("the chat store %T", core)
	}
	accounts := assistants.AssistantAccounts{
		Accounts: chattest.Accounts{w.adaID: true, w.bob: true, w.agent: true}, Assistants: map[uuid.UUID]bool{},
		Owners: map[uuid.UUID]uuid.UUID{}, Services: map[uuid.UUID]bool{w.agent: true}, GuestIDs: map[uuid.UUID]bool{},
	}
	chats := chat.NewService(chatStore, accounts, membackend.New())
	rooms := channels.New(chats, chatStore)
	c, err := rooms.CreateChannel(w.ada, channels.NewChannel{Name: "room", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	d, err := rooms.OpenDirect(w.ada, []uuid.UUID{w.bob})
	if err != nil {
		t.Fatal(err)
	}
	w.channel, w.direct, w.messages = c.ID, d.ID, messages.New(chats, chatStore)
	w.withModule(t, chats)
	return w
}

// withModule builds the module on w's database with chat as its
// conversations, and makes it chat's port of invocations.
func (w *mentionWorld) withModule(t *testing.T, chats *chat.Service) {
	t.Helper()
	w.store = postgres.NewStore(w.pool, outbox.NewWriter(outbox.Table(w.pool), nil))
	err := w.store.InTx(t.Context(), func(ctx context.Context, tx invocations.Store) error {
		if err := tx.SetWorkspace(ctx, true, time.Now()); err != nil {
			return err
		}
		return tx.PutOptIn(ctx, invocations.Envelope{
			AgentID: w.agent, Version: invocations.EnvelopeVersion, Askers: invocations.AskersMembers, OptedInBy: w.adaID, OptedInAt: time.Now(),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	w.s = invocations.NewService(invocations.Ports{
		Store: w.store, Channels: chats, Members: chats, Lines: chats,
		People:   invocationstest.People{Agents: []uuid.UUID{w.agent}},
		Agents:   invocationstest.Agents{w.agent: {Account: invocations.Account{Kind: identity.KindService}, Owner: w.owner}},
		Webhooks: invocationstest.Webhooks{Hosts: map[uuid.UUID]string{w.agent: "agent.example"}},
		Accounts: invocationstest.Accounts{Of: map[uuid.UUID]identity.Kind{w.adaID: identity.KindPerson, w.agent: identity.KindService}},
	})
	w.port = &pausedInvocations{Chat: invocations.NewChat(w.s, func(string) bool { return true }), invoked: make(chan struct{}), resume: make(chan struct{})}
	chats.SetInvocations(w.port)
	w.resume = sync.OnceFunc(func() { close(w.port.resume) })
	t.Cleanup(w.resume)
}
