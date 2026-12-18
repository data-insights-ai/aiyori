// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// sealedWorld is a sealed poll of ada in a channel, on the real schema as
// the app login. The store reads nothing in a ciphertext, so the poll's
// message is a plain one.
type sealedWorld struct {
	t             *testing.T
	store         *postgres.Store
	ada, bob, cyd uuid.UUID
	channel, poll uuid.UUID
	now           time.Time
}

func newSealedWorld(t *testing.T) *sealedWorld {
	pool, _ := testdb.New(t)
	w := &sealedWorld{t: t, ada: uuid.NewV7(), bob: uuid.NewV7(), cyd: uuid.NewV7(), now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	w.store = postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(w.store, chattest.Accounts{w.ada: true, w.bob: true, w.cyd: true}, membackend.New(),
		chat.WithClock(func() time.Time { return w.now }))
	asAda := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.ada, Role: identity.RoleMember})
	c := must(channels.New(service, w.store).CreateChannel(asAda, channels.NewChannel{Name: "vault", Kind: chat.KindPublic}))(t)
	w.channel = c.ID
	w.poll = must(messages.New(service, w.store).Post(asAda, c.ID, chat.NewMessage{Markdown: "sealed"}))(t).ID
	return w
}

// cast stores user's ballot in a transaction that locks the poll first.
func (w *sealedWorld) cast(user uuid.UUID, ciphertext string, replace, keep bool) bool {
	w.t.Helper()
	var stored bool
	err := w.store.InTx(w.t.Context(), func(ctx context.Context, tx chat.Store) error {
		pg := tx.(*postgres.Store)
		if _, err := pg.SealedPollForUpdate(ctx, w.poll); err != nil {
			return err
		}
		var err error
		stored, err = pg.CastSealedBallot(ctx, chat.SealedBallot{MessageID: w.poll, UserID: user, Ciphertext: ciphertext, CastAt: w.now}, replace, keep)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return stored
}

// inTx runs fn on the store in a transaction.
func (w *sealedWorld) inTx(fn func(context.Context, *postgres.Store) error) {
	w.t.Helper()
	if err := w.store.InTx(w.t.Context(), func(ctx context.Context, tx chat.Store) error { return fn(ctx, tx.(*postgres.Store)) }); err != nil {
		w.t.Fatal(err)
	}
}

func (w *sealedWorld) heldBallots() []chat.SealedBallot {
	w.t.Helper()
	return must(w.store.HeldPartsOf(w.t.Context(), []uuid.UUID{w.poll}))(w.t).Ballots[w.poll]
}

// One ballot per voter, a replacement the hold keeps, the reader's page,
// closing once, and the export.
func TestSealedBallotsAgainstPostgreSQL(t *testing.T) {
	w := newSealedWorld(t)
	ctx := t.Context()
	closes := w.now.Add(time.Hour)
	p := chat.SealedPoll{MessageID: w.poll, Votes: chat.VotesChangeable, Ballot: chat.BallotOpen, ClosesAt: &closes}
	if err := w.store.InsertSealedPoll(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := w.store.InsertSealedPoll(ctx, chat.SealedPoll{MessageID: uuid.NewV7(), Votes: chat.VotesChangeable, Ballot: chat.BallotAnonymous}); err == nil {
		t.Error("an anonymous sealed poll: stored")
	}
	first := w.now
	if !w.cast(w.bob, "Ym9iOjE=", false, false) || w.cast(w.bob, "Ym9iOjI=", false, false) {
		t.Error("bob's first ballot not stored, or a second one without replace stored")
	}
	w.now = w.now.Add(time.Minute)
	if !w.cast(w.bob, "Ym9iOjI=", true, true) || !w.cast(w.cyd, "Y3lkOjE=", false, false) {
		t.Error("the replacement or cyd's ballot not stored")
	}
	if n := must(w.store.BallotCounts(ctx, []uuid.UUID{w.poll}, w.bob))(t)[w.poll]; n != (chat.BallotCount{Voters: 2, Voted: true}) {
		t.Errorf("counts %+v, want 2 voters and bob among them", n)
	}
	page := must(w.store.SealedBallotsAfter(ctx, w.poll, uuid.UUID{}, 10))(t)
	if len(page) != 2 || page[0].UserID.Compare(page[1].UserID) > 0 {
		t.Errorf("page %+v, want both by voter", page)
	}
	if kept := w.heldBallots(); len(kept) != 1 || kept[0].Ciphertext != "Ym9iOjE=" || !kept[0].CastAt.Equal(first) || !kept[0].ReplacedAt.Equal(w.now) {
		t.Errorf("held %+v, want bob's first ballot replaced now", kept)
	}
	if err := w.store.MarkSealedPollClosed(ctx, w.poll, w.now); err != nil {
		t.Fatal(err)
	}
	if err := w.store.MarkSealedPollClosed(ctx, w.poll, closes); err != nil {
		t.Fatal(err)
	}
	if p := must(w.store.SealedPollsOf(ctx, []uuid.UUID{w.poll}))(t)[w.poll]; p.ClosedAt == nil || !p.ClosedAt.Equal(w.now) {
		t.Errorf("poll %+v, want closed once", p)
	}
	data := must(w.store.PersonalData(ctx, w.bob))(t)
	if len(data.Ballots) != 1 || data.Ballots[0].ChannelID != w.channel || data.Ballots[0].Ciphertext != "Ym9iOjI=" {
		t.Errorf("bob's export %+v", data.Ballots)
	}
}

// An erasure and a deletion leave held ballots to the hold, and the
// release takes them and the deleted poll.
func TestHeldSealedBallotsAgainstPostgreSQL(t *testing.T) {
	w := newSealedWorld(t)
	ctx := t.Context()
	if err := w.store.InsertSealedPoll(ctx, chat.SealedPoll{MessageID: w.poll, Votes: chat.VotesChangeable, Ballot: chat.BallotOpen}); err != nil {
		t.Fatal(err)
	}
	w.cast(w.bob, "Ym9iOjE=", false, false)
	w.cast(w.cyd, "Y3lkOjE=", false, false)
	hold := chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{w.channel}}}
	w.inTx(func(ctx context.Context, tx *postgres.Store) error { return tx.ErasePersonal(ctx, w.bob, hold) })
	if n := must(w.store.BallotCounts(ctx, []uuid.UUID{w.poll}, w.bob))(t)[w.poll]; n.Voters != 1 || n.Voted {
		t.Errorf("after bob's erasure %+v, want cyd's ballot only", n)
	}
	if kept := w.heldBallots(); len(kept) != 1 || kept[0].UserID != w.bob || !kept[0].Kept {
		t.Errorf("held after the erasure %+v, want bob's ballot", kept)
	}
	w.inTx(func(ctx context.Context, tx *postgres.Store) error {
		if err := tx.KeepDeleted(ctx, w.poll, w.ada, w.now); err != nil {
			return err
		}
		return tx.MarkDeleted(ctx, w.poll, w.now)
	})
	if live := must(w.store.SealedBallotsOfMessages(ctx, []uuid.UUID{w.poll}))(t); len(live[w.poll]) != 0 {
		t.Errorf("live ballots of the deleted poll %+v, want none", live)
	}
	if kept := w.heldBallots(); len(kept) != 2 {
		t.Errorf("held after the deletion %+v, want cyd's too", kept)
	}
	w.inTx(func(ctx context.Context, tx *postgres.Store) error { _, err := tx.ReleaseUnheld(ctx, nil); return err })
	if kept := w.heldBallots(); len(kept) != 0 {
		t.Errorf("held after the release %+v, want none", kept)
	}
	if polls := must(w.store.SealedPollsOf(ctx, []uuid.UUID{w.poll}))(t); len(polls) != 0 {
		t.Errorf("the released deleted poll %+v, want gone", polls)
	}
}
