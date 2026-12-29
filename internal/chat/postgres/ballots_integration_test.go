// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/polls/blind"
	"github.com/data-insights-ai/aiyori/internal/chat/polls/blind/blindtest"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// blindWorld is an anonymous sealed poll of ada's, open an hour, on the
// real schema as the app login with a key-encryption key.
type blindWorld struct {
	t       *testing.T
	pool    *pgxbackend.Pool
	store   *postgres.Store
	polls   *polls.Service
	ada     uuid.UUID
	channel uuid.UUID
	poll    uuid.UUID
	key     chat.BallotKey
	now     time.Time
}

func newBlindWorld(t *testing.T) *blindWorld {
	pool, _ := testdb.New(t)
	w := &blindWorld{t: t, pool: pool, ada: uuid.NewV7(), now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	w.store = postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil), postgres.WithSecrets(newKEK(t)))
	service := chat.NewService(w.store, chattest.Accounts{w.ada: true}, membackend.New(), chat.WithClock(func() time.Time { return w.now }))
	w.polls = polls.New(service, w.store)
	asAda := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.ada, Role: identity.RoleMember})
	w.channel = must(channels.New(service, w.store).CreateChannel(asAda, channels.NewChannel{Name: "vault", Kind: chat.KindPublic}))(t).ID
	w.poll = must(messages.New(service, w.store).Post(asAda, w.channel, chat.NewMessage{Markdown: "sealed"}))(t).ID
	w.key = must(w.polls.BallotKey(asAda))(t)
	closes, since := w.now.Add(time.Hour), w.now.Add(-chat.BallotKeyAge)
	p := chat.PostedAnonymousPoll{
		MessageID: w.poll, Votes: chat.VotesChangeable, Ballot: chat.BallotAnonymous, ClosesAt: &closes,
		Author: uuid.NewV7(), KeyID: w.key.ID, Since: since, Digest: blindtest.Digest,
	}
	if ok := must(w.store.InsertAnonymousPoll(t.Context(), p))(t); ok {
		t.Fatal("posted with another's key")
	}
	p.Author = w.ada
	if ok := must(w.store.InsertAnonymousPoll(t.Context(), p))(t); !ok {
		t.Fatal("not posted with the author's key")
	}
	return w
}

// vote takes the person's token, as the service does in its transaction,
// and casts their ballot.
func (w *blindWorld) vote(user uuid.UUID) *blindtest.Voter {
	w.t.Helper()
	v := blindtest.NewVoter(w.t, w.key.Public, w.channel, w.poll)
	err := w.store.InTx(w.t.Context(), func(ctx context.Context, tx chat.Store) error {
		pg := tx.(*postgres.Store)
		p, err := pg.AnonymousPollForUpdate(ctx, w.poll)
		if err != nil {
			return err
		}
		if !bytes.Equal(p.Digest, blindtest.Digest) {
			w.t.Errorf("digest %x, want the one posted", p.Digest)
		}
		token := chat.BallotToken{MessageID: w.poll, UserID: user, Epoch: 1, Digest: p.Digest, Blinded: v.Blinded, Signature: make([]byte, 64)}
		if err := pg.InsertBallotToken(ctx, token); err != nil {
			return err
		}
		signed, err := blind.Sign(p.Private, v.Blinded)
		if err == nil {
			v.Finish(signed)
		}
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.polls.CastAnonymousBallot(w.t.Context(), v.Ballot(1)); err != nil {
		w.t.Fatal(err)
	}
	return v
}

// strings are the rows of a query of one text column.
func (w *blindWorld) strings(query string) []string {
	w.t.Helper()
	rows := must(w.pool.Pool().Query(w.t.Context(), query))(w.t)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// After closing neither the order of the rows in the table, nor the
// transactions that wrote them, nor a column tells when a token or a
// ballot came, and the key that signs is gone.
func TestClosingAnAnonymousPollForgetsTheOrderOfItsVotes(t *testing.T) {
	w := newBlindWorld(t)
	people := []uuid.UUID{uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()}
	for _, id := range slices.Backward(people) {
		w.vote(id)
	}
	if n := w.strings(`SELECT count(DISTINCT xmin::text)::text FROM chat.ballot_tokens`); n[0] != "6" {
		t.Fatalf("%s writers while open; the test sees nothing", n)
	}
	w.now = w.now.Add(time.Hour)
	if n, err := w.polls.Round(t.Context()); err != nil || n != 1 {
		t.Fatalf("round: %d, %v", n, err)
	}
	for table, key := range map[string]string{"chat.ballot_tokens": "user_id", "chat.anonymous_ballots": "key"} {
		if n := w.strings(`SELECT count(DISTINCT xmin::text)::text FROM ` + table); n[0] != "1" {
			t.Errorf("%s: written by %s transactions, want one", table, n)
		}
		got := w.strings(`SELECT ` + key + `::text FROM ` + table + ` ORDER BY ctid`)
		want := w.strings(`SELECT ` + key + `::text FROM ` + table + ` ORDER BY ` + key)
		if !slices.Equal(got, want) || len(got) != 6 {
			t.Errorf("%s stands in %v, want by key %v", table, got, want)
		}
	}
	columns := w.strings(`SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = 'chat' AND table_name IN ('ballot_tokens', 'anonymous_ballots') AND data_type LIKE 'timestamp%'`)
	if len(columns) != 0 {
		t.Errorf("%v keep a time", columns)
	}
	shared := w.strings(`SELECT column_name FROM information_schema.columns WHERE table_schema = 'chat' AND table_name = 'ballot_tokens'
		INTERSECT SELECT column_name FROM information_schema.columns WHERE table_schema = 'chat' AND table_name = 'anonymous_ballots'`)
	slices.Sort(shared)
	if strings.Join(shared, ",") != "message_id,signature" { // each signed by its own key
		t.Errorf("tokens and ballots share %v", shared)
	}
	p, err := w.store.AnonymousPollForUpdate(t.Context(), w.poll)
	if err != nil || p.Private != nil || p.ClosedAt == nil {
		t.Errorf("closed %+v, private key kept %t, %v", p.SealedPoll, p.Private != nil, err)
	}
	n := must(w.store.BallotCounts(t.Context(), []uuid.UUID{w.poll}, people[0]))(t)[w.poll]
	if n != (chat.BallotCount{Voters: 6, Voted: true}) {
		t.Errorf("counts %+v", n)
	}
}

// One token a member, one ballot a token, the last revision of it; while
// the poll is open nothing but that is told.
func TestAnonymousBallotsWhileOpen(t *testing.T) {
	w := newBlindWorld(t)
	ctx := t.Context()
	bob := uuid.NewV7()
	v := w.vote(bob)
	if n := must(w.store.BallotCounts(ctx, []uuid.UUID{w.poll}, bob))(t)[w.poll]; n != (chat.BallotCount{Voted: true}) {
		t.Errorf("counts while open %+v, want none but that bob voted", n)
	}
	second := v.Ballot(2)
	if err := w.polls.CastAnonymousBallot(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err := w.polls.CastAnonymousBallot(ctx, second); err != nil {
		t.Errorf("the same again: %v", err)
	}
	if err := w.polls.CastAnonymousBallot(ctx, v.Ballot(1)); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("an earlier one after: %v, want 409", err)
	}
	again := chat.BallotToken{MessageID: w.poll, UserID: bob, Digest: blindtest.Digest, Blinded: make([]byte, 384), Signature: make([]byte, 64)}
	err := w.store.InsertBallotToken(ctx, again)
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a second token: %v, want 409", err)
	}
	if voted := must(w.store.PersonalData(ctx, bob))(t).Voted; len(voted) != 1 || voted[0].MessageID != w.poll {
		t.Errorf("bob's export: %+v", voted)
	}
	if held := must(w.store.HeldAnonymousPolls(ctx, []uuid.UUID{w.poll}))(t)[w.poll]; held != nil {
		t.Errorf("a hold's export while open %+v, want nothing: two of them would tell who voted between", held)
	}
}

// Erasing a person leaves the count of requests, and the ballot, which
// nothing says is theirs; a hold keeps the request. Deleting the poll
// takes all of it.
func TestErasingAnAnonymousVoterAndPoll(t *testing.T) {
	w := newBlindWorld(t)
	ctx := t.Context()
	bob, cyd := uuid.NewV7(), uuid.NewV7()
	w.vote(bob)
	w.vote(cyd)
	w.vote(w.ada)
	hold := chat.Held{{Channels: []uuid.UUID{w.channel}}}
	erase := func(id uuid.UUID, h chat.Held) {
		if err := w.store.InTx(ctx, func(ctx context.Context, tx chat.Store) error { return tx.(*postgres.Store).ErasePersonal(ctx, id, h) }); err != nil {
			t.Fatal(err)
		}
	}
	erase(cyd, hold)
	erase(bob, nil)
	w.now = w.now.Add(time.Hour)
	_ = must(w.polls.Round(ctx))(t)
	tokens, erased, err := w.store.BallotTokensAfter(ctx, w.poll, uuid.UUID{}, 10)
	if err != nil || erased != 1 || len(tokens) != 2 || slices.ContainsFunc(tokens, func(b chat.BallotToken) bool { return b.UserID == bob }) {
		t.Errorf("tokens %+v, erased %d, %v, want the held one among two and bob's erased", tokens, erased, err)
	}
	first := must(w.store.AnonymousBallotsAfter(ctx, w.poll, nil, 1))(t)
	rest := must(w.store.AnonymousBallotsAfter(ctx, w.poll, first[0].Key, 10))(t)
	if len(rest) != 2 || bytes.Compare(first[0].Key, rest[0].Key) >= 0 {
		t.Errorf("pages %d, %d, want one and two by key", len(first), len(rest))
	}
	if held := must(w.store.HeldAnonymousPolls(ctx, []uuid.UUID{w.poll}))(t)[w.poll]; len(held.Ballots) != 3 {
		t.Errorf("a hold's export once closed %+v, want every ciphertext", held)
	}
	if err := w.store.InTx(ctx, func(ctx context.Context, tx chat.Store) error { return tx.DeleteSealedPoll(ctx, w.poll) }); err != nil {
		t.Fatal(err)
	}
	if left := w.strings(`SELECT key::text FROM chat.anonymous_ballots`); len(left) != 0 {
		t.Errorf("%d ballots left of the deleted poll", len(left))
	}
}

// An erasure that runs into the closing, which writes every token anew,
// waits for it and takes the person's new one; it does not pass by a row
// its snapshot has not seen.
func TestErasingAVoterAsThePollCloses(t *testing.T) {
	w := newBlindWorld(t)
	ctx := t.Context()
	bob := uuid.NewV7()
	for _, id := range []uuid.UUID{bob, uuid.NewV7(), w.ada} {
		w.vote(id)
	}
	erased := make(chan error, 1)
	err := w.store.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		pg := tx.(*postgres.Store)
		if _, err := pg.AnonymousPollForUpdate(ctx, w.poll); err != nil {
			return err
		}
		if _, err := pg.CloseAnonymousPoll(ctx, w.poll, w.now.Add(time.Hour), 3); err != nil {
			return err
		}
		go func() {
			erased <- w.store.InTx(t.Context(), func(ctx context.Context, tx chat.Store) error {
				return tx.(*postgres.Store).ErasePersonal(ctx, bob, nil)
			})
		}()
		testdb.AwaitLockWait(t, w.pool, 1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-erased; err != nil {
		t.Fatal(err)
	}
	tokens, n, err := w.store.BallotTokensAfter(ctx, w.poll, uuid.UUID{}, 10)
	if err != nil || n != 1 || len(tokens) != 2 || slices.ContainsFunc(tokens, func(b chat.BallotToken) bool { return b.UserID == bob }) {
		t.Errorf("%d tokens, erased %d, %v, want the two others' and bob's erased", len(tokens), n, err)
	}
}

// A signing key no poll was posted with is of no use after its hour, and
// the round deletes it, whether or not anybody makes another.
func TestTheRoundDeletesUnusedBallotKeys(t *testing.T) {
	w := newBlindWorld(t)
	asAda := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.ada, Role: identity.RoleMember})
	_ = must(w.polls.BallotKey(asAda))(t)
	for _, step := range []struct {
		after time.Duration
		left  string
	}{{chat.BallotKeyAge / 2, "1"}, {chat.BallotKeyAge, "0"}} {
		w.now = w.now.Add(step.after)
		_ = must(w.polls.Round(t.Context()))(t)
		if n := w.strings(`SELECT count(*)::text FROM chat.ballot_keys`); n[0] != step.left {
			t.Errorf("%s keys %v on, want %s", n[0], step.after, step.left)
		}
	}
}

// Two ballots would tell each voter the other's: closing deletes them, so
// neither a list, a count nor a hold's export has them; who voted stays.
func TestClosingDeletesTooFewAnonymousBallots(t *testing.T) {
	w := newBlindWorld(t)
	ctx := t.Context()
	bob := uuid.NewV7()
	w.vote(bob)
	w.vote(uuid.NewV7())
	w.now = w.now.Add(time.Hour)
	_ = must(w.polls.Round(ctx))(t)
	if left := w.strings(`SELECT key::text FROM chat.anonymous_ballots`); len(left) != 0 {
		t.Errorf("%d ballots kept, want none", len(left))
	}
	if n := must(w.store.BallotCounts(ctx, []uuid.UUID{w.poll}, bob))(t)[w.poll]; n != (chat.BallotCount{Voted: true}) {
		t.Errorf("counts %+v, want none but that bob voted", n)
	}
	if held := must(w.store.HeldAnonymousPolls(ctx, []uuid.UUID{w.poll}))(t)[w.poll]; held == nil || len(held.Voters) != 2 || len(held.Ballots) != 0 {
		t.Errorf("a hold's export %+v, want who voted and no ballot", held)
	}
}
