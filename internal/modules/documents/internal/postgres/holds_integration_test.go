// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

type (
	core  = chat.Service
	posts = messages.Service
	tells = presence.Service
	rooms = channels.Service
	// chats is the core with the parts that post, tell and list.
	chats struct {
		*core
		*posts
		*tells
		*rooms
	}
)

// accounts rebuilds a member as the principal of a system run.
type accounts struct{ chattest.Accounts }

func (accounts) PrincipalOf(_ context.Context, id, _ uuid.UUID) (identity.Principal, error) {
	return identity.Principal{UserID: id, Role: identity.RoleMember}, nil
}

// held is a document of ada's on the real stores, with two versions a day
// apart; ben wrote the first and nothing in its thread.
type held struct {
	pool              *pgxbackend.Pool
	service           *documents.Service
	holds             *chattest.HeldNow
	accounts          chattest.Accounts
	audit             *audittest.Recorder
	ada, ben          context.Context
	benID             uuid.UUID
	d                 documents.Text
	now, between      time.Time
	auditedBeforehand int
}

func newHeld(t *testing.T) *held {
	t.Helper()
	pool, _ := testdb.New(t)
	adaID, benID := uuid.NewV7(), uuid.NewV7()
	h := &held{
		pool: pool, holds: &chattest.HeldNow{}, accounts: chattest.Accounts{adaID: true, benID: true}, audit: &audittest.Recorder{}, benID: benID,
		now: time.Now().Add(-10 * 24 * time.Hour),
	}
	member := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	}
	h.ada, h.ben = member(adaID), member(benID)
	clock := func() time.Time { return h.now }
	store := testdb.ChatStore(pool)
	chatCore := chat.NewService(store, h.accounts, membackend.New(), chat.WithAudit(h.audit), chat.WithClock(clock))
	chatCore.SetHolds(h.holds)
	made := channels.New(chatCore, store)
	h.service = documents.NewService(
		postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil)),
		chats{chatCore, messages.New(chatCore, store), presence.New(chatCore, store), made}, accounts{h.accounts}, h.audit,
		documents.WithClock(clock), documents.WithRecords(records.New(chatCore, store)),
	)
	chatCore.SetAttached(h.service)

	room, err := made.CreateChannel(h.ada, channels.NewChannel{Name: "plans", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := made.AddMember(h.ada, room.ID, benID); err != nil {
		t.Fatal(err)
	}
	if h.d, err = h.service.Create(h.ada, room.ID, "Plan"); err != nil {
		t.Fatal(err)
	}
	for i, by := range []context.Context{h.ben, h.ada} {
		if _, err := h.service.Send(by, h.d.ID, documentstest.Typing(i, "text ")); err != nil {
			t.Fatal(err)
		}
		h.now = h.now.Add(time.Hour)
		if n, err := h.service.SaveVersions(t.Context()); err != nil || n != 1 {
			t.Fatalf("kept %d versions: %v", n, err)
		}
		if i == 0 {
			h.between = h.now
		}
		h.now = h.now.Add(24 * time.Hour)
	}
	h.auditedBeforehand = len(h.audit.Entries())
	return h
}

// The removals: each reports what it says when a hold keeps the document.
func (h *held) removals() map[string]func(context.Context) error {
	expire := func(before time.Time) func(context.Context) error {
		return func(ctx context.Context) error {
			n, err := h.service.Expire(ctx, h.now, []records.Expiry{{Before: before}})
			if err == nil && n != (documents.Removed{}) {
				err = errors.New("something was removed")
			}
			return err
		}
	}
	return map[string]func(context.Context) error{
		"expire whole": expire(h.now),
		"prune":        expire(h.between),
		"delete": func(context.Context) error {
			if err := h.service.Delete(h.ada, h.d.ID); !errors.Is(err, documents.ErrKept) {
				return errors.Join(errors.New("not refused"), err)
			}
			return nil
		},
	}
}

// whole checks that nothing of the document is gone or on record as gone.
func (h *held) whole(t *testing.T) {
	t.Helper()
	versions, _, err := h.service.Versions(h.ada, h.d.ID, 0, 10)
	if err != nil || len(versions) != 2 {
		t.Errorf("versions left: %+v %v", versions, err)
	}
	commits, _, err := h.service.Commits(h.ada, h.d.ID, 0, 10)
	if err != nil || len(commits) != 2 {
		t.Errorf("commits left: %d %v", len(commits), err)
	}
	if e := h.audit.Entries(); len(e) != h.auditedBeforehand {
		t.Errorf("on record: %+v", e[h.auditedBeforehand:])
	}
}

// Every removal waits for a hold that is being placed and then keeps what
// it covers: here by ben, who wrote in the document and not in its thread,
// so that only the documents module's own question can tell.
func TestARemovalWaitsForAHoldBeingPlaced(t *testing.T) {
	for _, name := range []string{"expire whole", "prune", "delete"} {
		t.Run(name, func(t *testing.T) {
			h := newHeld(t)
			placing, err := h.pool.Pool().Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = placing.Rollback(context.WithoutCancel(t.Context())) }()
			if _, err := placing.Exec(t.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, chat.HoldsLock); err != nil {
				t.Fatal(err)
			}
			remove, done := h.removals()[name], make(chan error, 1)
			go func() { done <- remove(t.Context()) }()
			testdb.AwaitLockWait(t, h.pool, 1)
			h.holds.Now = chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{h.benID}}}
			if err := placing.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Error(err)
			}
			h.whole(t)
		})
	}
}

// A custodian's plain reply under way when the document is deleted or
// expires keeps all of it: the removal waits on the thread's first message
// and asks the holds again. The custodian has no other part in it.
func TestAReplyUnderWayKeepsTheDocument(t *testing.T) {
	for _, name := range []string{"expire whole", "delete"} {
		t.Run(name, func(t *testing.T) {
			h := newHeld(t)
			eveID := uuid.NewV7()
			h.accounts[eveID] = true
			h.holds.Now = chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{eveID}}}
			stalled := testdb.NewStalled(h.pool)
			defer stalled.Release()
			replying := chat.NewService(stalled, h.accounts, membackend.New())
			store := testdb.ChatStore(h.pool)
			if _, err := channels.New(chat.NewService(store, h.accounts, membackend.New()), store).AddMember(h.ada, h.d.ChannelID, eveID); err != nil {
				t.Fatal(err)
			}
			eve := identity.WithPrincipal(t.Context(), identity.Principal{UserID: eveID, Role: identity.RoleMember, SessionID: uuid.NewV7()})
			replied := make(chan error, 1)
			go func() {
				_, err := messages.New(replying, stalled).Post(eve, h.d.ChannelID, chat.NewMessage{Markdown: "evidence", ThreadRootID: h.d.MessageID})
				replied <- err
			}()
			select {
			case <-stalled.Inserted:
			case err := <-replied:
				t.Fatalf("the reply ended early: %v", err)
			}
			remove, done := h.removals()[name], make(chan error, 1)
			go func() { done <- remove(t.Context()) }()
			testdb.AwaitLockWait(t, h.pool, 1)
			stalled.Release()
			if err := <-replied; err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Error(err)
			}
			h.whole(t)
			var left int
			const thread = `SELECT count(*) FROM chat.messages WHERE id = $1 OR thread_root_id = $1`
			if err := h.pool.Pool().QueryRow(t.Context(), thread, h.d.MessageID).Scan(&left); err != nil || left != 2 {
				t.Errorf("%d messages of the thread are left: %v", left, err)
			}
		})
	}
}
