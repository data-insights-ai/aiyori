// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// chat.held keeps what the Go rule keeps: a custodian's messages anywhere
// and those of their direct conversations, a held channel's, within the
// range; a deletion keeps its versions and file, retention and the purge
// leave them, and once released both remove them.
func TestHoldsKeepMessagesInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	blobs := membackend.New()
	holds := &chattest.HeldNow{}
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, blobs, chat.WithClock(func() time.Time { now = now.Add(time.Second); return now }))
	service.SetHolds(holds)
	rooms, posts, kept, uploads := channels.New(service, store), messages.New(service, store), records.New(service, store), files.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	general := must(rooms.CreateChannel(asBob, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	held := must(rooms.CreateChannel(asBob, channels.NewChannel{Name: "held", Kind: chat.KindPublic}))(t)
	must(rooms.Join(asAda, general.ID))(t)
	direct := must(rooms.OpenDirect(asBob, []uuid.UUID{ada}))(t)
	file := must(uploads.Upload(asAda, general.ID, chat.Upload{Name: "a.txt", ContentType: "text/plain", Body: strings.NewReader("terms")}))(t)
	says := must(posts.Post(asAda, general.ID, chat.NewMessage{Markdown: "ada says", AttachmentIDs: []uuid.UUID{file.ID}}))(t)
	toAda := must(posts.Post(asBob, direct.ID, chat.NewMessage{Markdown: "to ada"}))(t)
	inHeld := must(posts.Post(asBob, held.ID, chat.NewMessage{Markdown: "in held"}))(t)
	alone := must(posts.Post(asBob, general.ID, chat.NewMessage{Markdown: "bob alone"}))(t)
	holds.Now = chat.Held{{Custodians: []uuid.UUID{ada}}, {Channels: []uuid.UUID{held.ID}, To: now.Add(time.Hour)}}

	for id, want := range map[uuid.UUID]bool{says.ID: true, toAda.ID: true, inHeld.ID: true, alone.ID: false} {
		if got, err := store.Covered(t.Context(), id, holds.Now); err != nil || got != want {
			t.Errorf("Covered(%s) = %v, %v; want %v", id, got, err, want)
		}
	}
	if err := posts.Delete(asAda, says.ID); err != nil {
		t.Fatal(err)
	}
	now = now.Add(48 * time.Hour)
	if n, err := kept.ExpireMessages(t.Context(), records.Expiry{Before: now}); err != nil || n != 1 {
		t.Fatalf("expired %d, %v; want bob's own message alone", n, err)
	}
	if n, err := uploads.PurgeAttachments(t.Context(), time.Hour); err != nil || n != 0 {
		t.Errorf("purged %d held files, %v", n, err)
	}
	got := afterJoinLine(t, collectHeld(t, kept, holds.Now[0]), ada)
	if len(got) != 2 || got[0].ID != says.ID || got[0].Deletion == nil || got[0].Deletion.By != ada ||
		len(got[0].Versions) != 1 || got[0].Versions[0].Markdown != "ada says" || len(got[0].Attachments) != 1 {
		t.Fatalf("held export %+v", got)
	}
	// HeldOf counts that line too: her held messages are it and what she said.
	if counts, err := kept.HeldOf(t.Context(), ada, holds.Now); err != nil || counts != (records.HeldCounts{Messages: 2, Files: 1}) {
		t.Errorf("HeldOf = %+v, %v", counts, err)
	}

	holds.Now = nil
	released(t, kept, uploads, now)
}

// afterJoinLine checks that a custodian's export starts with the line
// that they joined the channel, which is theirs
// (docs/explanation/system-messages.md), and returns the rest.
func afterJoinLine(t *testing.T, got []records.HeldMessage, custodian uuid.UUID) []records.HeldMessage {
	t.Helper()
	if len(got) == 0 || got[0].System == nil || got[0].AuthorID != custodian {
		t.Fatalf("held export %+v", got)
	}
	return got[1:]
}

// released checks that, with no hold left, the sweep, the purge and
// retention take what the holds kept.
func released(t *testing.T, kept *records.Service, uploads *files.Service, now time.Time) {
	t.Helper()
	if n, err := kept.ReleaseUnheld(t.Context()); err != nil || n != 1 {
		t.Errorf("released %d, %v", n, err)
	}
	if n, err := uploads.PurgeAttachments(t.Context(), time.Hour); err != nil || n != 1 {
		t.Errorf("purged %d after the release, %v", n, err)
	}
	// The held messages and the line that ada joined go.
	if n, err := kept.ExpireMessages(t.Context(), records.Expiry{Before: now}); err != nil || n != 4 {
		t.Errorf("expired %d after the release, %v", n, err)
	}
}

// A removal waits for a change of the holds that holds HoldsLock and then
// reads the holds it committed: a deletion racing a new hold keeps the
// message.
func TestADeletionWaitsForAHoldBeingCreatedInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada := uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	holds := &chattest.HeldNow{}
	service := chat.NewService(store, chattest.Accounts{ada: true}, membackend.New())
	service.SetHolds(holds)
	rooms, posts, kept := channels.New(service, store), messages.New(service, store), records.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	room := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "room", Kind: chat.KindPublic}))(t)
	m := must(posts.Post(asAda, room.ID, chat.NewMessage{Markdown: "evidence"}))(t)

	creating, err := pool.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := creating.Exec(t.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, chat.HoldsLock); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- posts.Delete(asAda, m.ID) }()
	testdb.AwaitLockWait(t, pool, 1)
	holds.Now = chat.Held{{Channels: []uuid.UUID{room.ID}}}
	if err := creating.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for h, err := range kept.HeldMessages(t.Context(), holds.Now[0], uuid.UUID{}, uuid.UUID{}) {
		if err != nil || h.Deletion == nil || len(h.Versions) != 1 {
			t.Errorf("the deletion that waited kept %+v, %v", h, err)
		}
	}
}

func collectHeld(t *testing.T, kept *records.Service, hold chat.Hold) []records.HeldMessage {
	t.Helper()
	var out []records.HeldMessage
	for m, err := range kept.HeldMessages(t.Context(), hold, uuid.UUID{}, uuid.UUID{}) {
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// A reply a hold covers that commits while the retention waits on its
// thread's root keeps the thread: the retention locks the roots it chose
// and checks the holds again after the lock.
func TestAReplyCommittedDuringRetentionKeepsItsThread(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	holds := &chattest.HeldNow{Now: chat.Held{{Custodians: []uuid.UUID{ada}}}}
	accounts := chattest.Accounts{ada: true, bob: true}
	service := chat.NewService(store, accounts, membackend.New())
	service.SetHolds(holds)
	stalled := testdb.NewStalled(pool)
	replying := chat.NewService(stalled, accounts, membackend.New())
	replying.SetHolds(holds)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	room := must(channels.New(service, store).CreateChannel(asBob, channels.NewChannel{Name: "room", Kind: chat.KindPublic}))(t)
	must(channels.New(service, store).Join(asAda, room.ID))(t)
	root := must(messages.New(service, store).Post(asBob, room.ID, chat.NewMessage{Markdown: "bob asks"}))(t)

	replied := make(chan error, 1)
	go func() {
		_, err := messages.New(replying, stalled).Post(asAda, room.ID, chat.NewMessage{Markdown: "ada answers", ThreadRootID: root.ID})
		replied <- err
	}()
	<-stalled.Inserted
	type result struct {
		n   int
		err error
	}
	expired := make(chan result, 1)
	go func() {
		n, err := records.New(service, store).ExpireMessages(t.Context(), records.Expiry{Before: time.Now().Add(time.Hour)})
		expired <- result{n, err}
	}()
	testdb.AwaitLockWait(t, pool, 1)
	stalled.Release()
	if err := <-replied; err != nil {
		t.Fatal(err)
	}
	if r := <-expired; r.err != nil || r.n != 0 {
		t.Fatalf("expired %d, %v; want the thread kept for ada's reply", r.n, r.err)
	}
}

// A demo visitor's erasure keeps its message in a held channel and its
// thread a custodian replied in, removes the rest, and ends although the
// held messages stay the visitor's.
func TestErasingAVisitorKeepsWhatAHoldCoversInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, visitor := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	holds := &chattest.HeldNow{}
	service := chat.NewService(store, chattest.Accounts{ada: true, visitor: true}, membackend.New())
	service.SetHolds(holds)
	rooms, posts, kept := channels.New(service, store), messages.New(service, store), records.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asVisitor := identity.WithPrincipal(context.Background(), identity.Principal{UserID: visitor, Role: identity.RoleMember})
	held := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "held", Kind: chat.KindPublic}))(t)
	other := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "other", Kind: chat.KindPublic}))(t)
	must(rooms.Join(asVisitor, held.ID))(t)
	must(rooms.Join(asVisitor, other.ID))(t)
	inHeld := must(posts.Post(asVisitor, held.ID, chat.NewMessage{Markdown: "in held"}))(t)
	answered := must(posts.Post(asVisitor, other.ID, chat.NewMessage{Markdown: "answered"}))(t)
	reply := must(posts.Post(asAda, other.ID, chat.NewMessage{Markdown: "custodian's reply", ThreadRootID: answered.ID}))(t)
	gone := must(posts.Post(asVisitor, other.ID, chat.NewMessage{Markdown: "gone"}))(t)
	holds.Now = chat.Held{{Custodians: []uuid.UUID{ada}, Channels: []uuid.UUID{held.ID}}}

	for range 2 {
		if err := kept.EraseVisitor(t.Context(), visitor); err != nil {
			t.Fatal(err)
		}
	}
	var left []uuid.UUID
	ids := []uuid.UUID{inHeld.ID, answered.ID, reply.ID, gone.ID}
	rows, err := pool.Pool().Query(t.Context(), "SELECT id FROM chat.messages WHERE id = ANY($1) ORDER BY id", ids)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		left = append(left, id)
	}
	rows.Close()
	if len(left) != 3 || slices.Contains(left, gone.ID) {
		t.Errorf("after the erasure %v stay; want the three held ones", left)
	}
}
