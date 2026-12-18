// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"maps"
	"slices"
	"strings"
	"testing"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// anonymousPoll posts an anonymous poll of three colors as ada.
func (w *pollWorld) anonymousPoll(t *testing.T, votes chat.PollVotes) chat.MessageView {
	t.Helper()
	return must(w.posts.Post(w.as(w.ada), w.channel, chat.NewMessage{Markdown: "Which color?", Poll: &chat.NewPoll{
		Options: []string{"Red", "Green", "Blue"}, Ballot: chat.BallotAnonymous, Votes: votes,
	}}))(t)
}

func (w *pollWorld) voteAs(id uuid.UUID, m chat.MessageView, replace bool, value string) error {
	_, err := w.buttons.Answer(w.as(id), m.ID, chat.Answering{
		Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: []string{value}}}, Replace: replace,
	})
	return err
}

// rows is what the anonymous poll of m keeps in its tables: the voters,
// the counters, the filed choices, whether a secret is left and how many
// answers name a voter; and how many transactions last wrote its voters
// and counters (xmin), which a final vote writes together.
type rows struct {
	voters   []uuid.UUID
	counters map[string]int
	filed    int
	secret   bool
	answers  int
	writers  int
}

func (w *pollWorld) rowsOf(t *testing.T, m chat.MessageView) rows {
	t.Helper()
	ctx, db := t.Context(), w.pool.Pool()
	out := rows{counters: map[string]int{}}
	voters, err := db.Query(ctx, `SELECT user_id FROM chat.poll_voters WHERE message_id = $1 ORDER BY user_id`, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	for voters.Next() {
		var id uuid.UUID
		err := voters.Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		out.voters = append(out.voters, id)
	}
	counters, err := db.Query(ctx, `SELECT value, votes FROM chat.poll_counters WHERE message_id = $1`, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	for counters.Next() {
		var v string
		var n int
		err := counters.Scan(&v, &n)
		if err != nil {
			t.Fatal(err)
		}
		out.counters[v] = n
	}
	err = db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM chat.poll_choices WHERE message_id = $1),
		(SELECT secret IS NOT NULL FROM chat.anonymous_polls WHERE message_id = $1),
		(SELECT count(*) FROM chat.interaction_answers WHERE message_id = $1),
		(SELECT count(DISTINCT x) FROM (
			SELECT xmin::text AS x FROM chat.poll_voters WHERE message_id = $1
			UNION ALL SELECT xmin::text FROM chat.poll_counters WHERE message_id = $1) w)`, m.ID).
		Scan(&out.filed, &out.secret, &out.answers, &out.writers)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// After closing, no row links a voter to a choice: no answer, no filed
// choice, no secret, and one transaction, the closing, last wrote every
// voter and counter. The hold keeps who voted.
func TestNoRowLinksAnAnonymousVoterToAChoiceAfterClosing(t *testing.T) {
	for _, votes := range []chat.PollVotes{chat.VotesChangeable, chat.VotesFinal} {
		t.Run(string(votes), func(t *testing.T) { closeAgainstPostgreSQL(t, votes) })
	}
}

func closeAgainstPostgreSQL(t *testing.T, votes chat.PollVotes) {
	w := newPollWorld(t)
	m := w.anonymousPoll(t, votes)
	for id, value := range map[uuid.UUID]string{w.ada: "1", w.bob: "2", w.cyd: "2"} {
		err := w.voteAs(id, m, false, value)
		if err != nil {
			t.Fatal(err)
		}
	}
	before := w.rowsOf(t, m)
	if before.answers != 0 || votes == chat.VotesChangeable && (before.filed != 3 || !before.secret || len(before.counters) != 0) {
		t.Fatalf("before closing: %+v", before)
	}
	open := must(w.service.Message(w.as(w.bob), m.ID))(t).Interaction.Poll
	if open.CountsShown || open.Voters != 0 || open.Options[1].Votes != 0 {
		t.Errorf("before closing bob sees %+v, want nothing counted", open)
	}
	_, err := w.buttons.UpdateInteraction(w.as(w.ada), m.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	got := w.rowsOf(t, m)
	want := sorted(w.ada, w.bob, w.cyd)
	if !slices.Equal(got.voters, want) || !maps.Equal(got.counters, map[string]int{"1": 1, "2": 2}) ||
		got.filed != 0 || got.secret || got.answers != 0 || got.writers != 1 {
		t.Errorf("after closing: %+v", got)
	}
	seen := must(w.service.Message(w.as(w.bob), m.ID))(t).Interaction.Poll
	if !seen.CountsShown || seen.Voters != 3 || seen.Options[1].Votes != 2 || seen.Linkable || seen.Mine != nil {
		t.Errorf("bob sees %+v", seen)
	}
}

// A deleted anonymous poll the hold keeps is sealed at once: the hold
// keeps who voted, no choice.
func TestAHeldDeletedAnonymousPollIsSealed(t *testing.T) {
	w := newPollWorld(t)
	m := w.anonymousPoll(t, chat.VotesChangeable)
	err := w.voteAs(w.bob, m, false, "1")
	if err != nil {
		t.Fatal(err)
	}
	err = w.posts.Delete(w.as(w.ada), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := w.rowsOf(t, m)
	if got.filed != 0 || got.secret || got.counters["1"] != 1 || !slices.Equal(got.voters, []uuid.UUID{w.bob}) {
		t.Errorf("the held deleted poll keeps %+v", got)
	}
}

// An erased voter's filed choice still counts, under no key; that they
// voted goes but where a hold keeps it. Their export names the poll, not
// the choice.
func TestErasingAnAnonymousVoterAgainstPostgreSQL(t *testing.T) {
	w := newPollWorld(t)
	m := w.anonymousPoll(t, chat.VotesChangeable)
	for _, id := range []uuid.UUID{w.bob, w.cyd} {
		err := w.voteAs(id, m, false, "3")
		if err != nil {
			t.Fatal(err)
		}
	}
	d := must(w.kept.PersonalDataOf(t.Context(), w.bob))(t)
	if len(d.Voted) != 1 || d.Voted[0].MessageID != m.ID || d.Voted[0].ChannelID != w.channel || len(d.Answers) != 0 {
		t.Errorf("bob's export: %+v, %+v", d.Voted, d.Answers)
	}
	err := w.erase(t.Context(), w.store, w.bob, chat.Held{w.hold})
	if err != nil {
		t.Fatal(err)
	}
	err = w.erase(t.Context(), w.store, w.cyd, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The hold keeps bob's vote under its key; cyd's choice counts under
	// none. No row names a voter while the poll is open.
	got := w.rowsOf(t, m)
	if got.filed != 1 || got.counters["3"] != 1 || len(got.voters) != 0 {
		t.Errorf("after the erasures: %+v, want bob's vote kept under its key and cyd's counted", got)
	}
	_, err = w.buttons.UpdateInteraction(w.as(w.ada), m.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	got = w.rowsOf(t, m)
	if got.filed != 0 || got.counters["3"] != 2 || !slices.Equal(got.voters, []uuid.UUID{w.bob}) {
		t.Errorf("after closing: %+v, want both choices counted and only the held voter", got)
	}
}

// While an anonymous poll is open no table holds a user id for it, so
// a reader of the database without SECRETS_KEK joins no voter to a
// choice, not even by the transaction that wrote both (xmin). Closing
// names those who voted: members, and a member who left since.
func TestNoTableNamesAnOpenAnonymousPollsVoters(t *testing.T) {
	for _, votes := range []chat.PollVotes{chat.VotesChangeable, chat.VotesFinal} {
		t.Run(string(votes), func(t *testing.T) { namedOnlyAtClosing(t, votes) })
	}
}

// A voter who left is still named at closing though retention removed
// the message of their leaving: the conversation notes who leaves it
// while an anonymous poll in it is open, until none is.
func TestClosingNamesAVoterWhoLeft(t *testing.T) {
	w := newPollWorld(t)
	m := w.anonymousPoll(t, chat.VotesFinal)
	w.voteAndLeave(t, m)
	_, err := w.pool.Pool().Exec(t.Context(), `DELETE FROM chat.messages WHERE channel_id = $1 AND system IS NOT NULL`, w.channel)
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.buttons.UpdateInteraction(w.as(w.ada), m.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	got := w.rowsOf(t, m)
	if !slices.Equal(got.voters, sorted(w.ada, w.bob)) {
		t.Errorf("after closing: %+v, want ada and bob, who left", got)
	}
	noted := w.leavers(t, w.bob)
	if noted != 0 {
		t.Errorf("bob still noted %d times; want not once no anonymous poll there is open", noted)
	}
}

// voteAndLeave has ada and bob vote on m, then bob leave.
func (w *pollWorld) voteAndLeave(t *testing.T, m chat.MessageView) {
	t.Helper()
	for _, id := range []uuid.UUID{w.ada, w.bob} {
		err := w.voteAs(id, m, false, "2")
		if err != nil {
			t.Fatal(err)
		}
	}
	err := channels.New(w.service, w.store).RemoveMember(w.as(w.bob), w.channel, w.bob)
	if err != nil {
		t.Fatal(err)
	}
}

// leavers is how often id is noted as having left a conversation.
func (w *pollWorld) leavers(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	err := w.pool.Pool().QueryRow(t.Context(), `SELECT count(*) FROM chat.poll_leavers WHERE user_id = $1`, id).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// That a person left a conversation goes with what else a poll would
// name them by: their erasure, but where a hold covers an open poll
// there; a demo visitor's forgetting; and the poll's deletion.
func TestPollLeaversGo(t *testing.T) {
	for name, c := range map[string]struct {
		gone func(w *pollWorld, m chat.MessageView) error
		kept int
	}{
		"erased": {func(w *pollWorld, _ chat.MessageView) error { return w.erase(t.Context(), w.store, w.bob, nil) }, 0},
		"erased, held": {func(w *pollWorld, _ chat.MessageView) error {
			return w.erase(t.Context(), w.store, w.bob, chat.Held{w.hold})
		}, 1},
		"a visitor gone": {func(w *pollWorld, _ chat.MessageView) error {
			// Back in, so forgetting takes a membership, as a visitor's.
			_, err := channels.New(w.service, w.store).Join(w.as(w.bob), w.channel)
			if err != nil {
				return err
			}
			return w.forget(t.Context(), w.bob, nil)
		}, 0},
		"the poll deleted": {func(w *pollWorld, m chat.MessageView) error {
			w.holds.Now = nil
			return w.posts.Delete(w.as(w.ada), m.ID)
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			w := newPollWorld(t)
			m := w.anonymousPoll(t, chat.VotesChangeable)
			w.voteAndLeave(t, m)
			before := w.leavers(t, w.bob)
			err := c.gone(w, m)
			if err != nil {
				t.Fatal(err)
			}
			after := w.leavers(t, w.bob)
			if before != 1 || after != c.kept {
				t.Errorf("bob noted %d times before, %d after; want 1, then %d", before, after, c.kept)
			}
		})
	}
}

// forget forgets id's memberships, as a demo visitor's are, but what
// held keeps.
func (w *pollWorld) forget(ctx context.Context, id uuid.UUID, held chat.Held) error {
	return w.store.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		_, err := tx.(interface {
			ForgetMember(context.Context, uuid.UUID, chat.Held) ([]uuid.UUID, error)
		}).ForgetMember(ctx, id, held)
		return err
	})
}

// A demo visitor forgotten while a hold covers an open anonymous poll
// they voted on is still named at closing: the hold keeps that they left.
func TestAVisitorForgottenUnderAHoldIsNamedAtClosing(t *testing.T) {
	w := newPollWorld(t)
	m := w.anonymousPoll(t, chat.VotesFinal)
	for _, id := range []uuid.UUID{w.ada, w.bob} {
		err := w.voteAs(id, m, false, "2")
		if err != nil {
			t.Fatal(err)
		}
	}
	err := w.forget(t.Context(), w.bob, chat.Held{w.hold})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.buttons.UpdateInteraction(w.as(w.ada), m.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	got := w.rowsOf(t, m)
	if !slices.Equal(got.voters, sorted(w.ada, w.bob)) {
		t.Errorf("after closing: %+v, want ada and bob, the visitor the hold keeps", got)
	}
}

func namedOnlyAtClosing(t *testing.T, votes chat.PollVotes) {
	w := newPollWorld(t)
	m := w.anonymousPoll(t, votes)
	for id, value := range map[uuid.UUID]string{w.ada: "1", w.bob: "2"} {
		err := w.voteAs(id, m, false, value)
		if err != nil {
			t.Fatal(err)
		}
	}
	err := channels.New(w.service, w.store).RemoveMember(w.as(w.bob), w.channel, w.bob)
	if err != nil {
		t.Fatal(err)
	}
	var named, linked int
	err = w.pool.Pool().QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM chat.poll_voters WHERE message_id = $1)
		  + (SELECT count(*) FROM chat.interaction_answers WHERE message_id = $1),
		(SELECT count(*) FROM chat.poll_voters v JOIN chat.poll_choices c USING (message_id)
		  WHERE c.message_id = $1 AND c.xmin = v.xmin)`, m.ID).Scan(&named, &linked)
	if err != nil {
		t.Fatal(err)
	}
	if named != 0 || linked != 0 {
		t.Errorf("while open %d rows name a voter, %d join a voter to a vote; want none", named, linked)
	}
	// Whom a reminder reaches: the members without a vote, by their keys.
	abstainers, err := w.store.PollAbstainers(t.Context(), m.ID)
	if err != nil || !slices.Equal(abstainers, []uuid.UUID{w.cyd}) {
		t.Errorf("abstainers %v, %v; want cyd", abstainers, err)
	}
	_, err = w.buttons.UpdateInteraction(w.as(w.ada), m.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	got := w.rowsOf(t, m)
	if !slices.Equal(got.voters, sorted(w.ada, w.bob)) || got.filed != 0 || !maps.Equal(got.counters, map[string]int{"1": 1, "2": 1}) {
		t.Errorf("after closing: %+v, want ada and bob, who left, and cyd not", got)
	}
}

// A vote and the closing at once: the closing waits for the vote's
// locks, then counts it and deletes its filed choice with the secret.
func TestAVoteAndTheClosingAtOnceLeaveNoFiledChoice(t *testing.T) {
	w := newPollWorld(t)
	m := w.anonymousPoll(t, chat.VotesChangeable)
	s, _, buttons := w.stalled(t, true)
	vote := func() error {
		_, err := buttons.Answer(w.as(w.bob), m.ID, chat.Answering{
			Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: []string{"2"}}},
		})
		return err
	}
	closing := func() error {
		_, err := w.buttons.UpdateInteraction(w.as(w.ada), m.ID, chat.InteractionChange{Close: true})
		return err
	}
	for _, err := range both(t, w, s, vote, closing) {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := w.rowsOf(t, m)
	if got.filed != 0 || got.secret || got.counters["2"] != 1 || !slices.Equal(got.voters, []uuid.UUID{w.bob}) {
		t.Errorf("after both: %+v", got)
	}
}

// erase erases id's personal data in chat, but where held keeps it.
func (w *pollWorld) erase(ctx context.Context, store chat.Store, id uuid.UUID, held chat.Held) error {
	return store.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		return tx.(interface {
			ErasePersonal(context.Context, uuid.UUID, chat.Held) error
		}).ErasePersonal(ctx, id, held)
	})
}

// The work role reads an anonymous poll only sealed: a closed poll's
// tally in the messages it reads, and of an open one that it has votes.
// It reads no table of the ballots: voters and counters read together
// while a poll is open would date each vote.
func TestTheWorkRoleReadsAnAnonymousPollOnlySealed(t *testing.T) {
	w := newPollWorld(t)
	closed, open := w.anonymousPoll(t, chat.VotesFinal), w.anonymousPoll(t, chat.VotesFinal)
	for _, id := range []uuid.UUID{w.ada, w.bob, w.cyd} {
		for _, m := range []chat.MessageView{closed, open} {
			err := w.voteAs(id, m, false, "2")
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	_, err := w.buttons.UpdateInteraction(w.as(w.ada), closed.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	workPool := testdb.Pool(t, w.db, "aiyori_work")
	work := postgres.NewStore(workPool, outbox.NewWriter(outbox.Table(w.pool), nil))
	reader := chat.NewService(work, chattest.Accounts{w.ada: true, w.bob: true, w.cyd: true}, membackend.New())
	want := map[uuid.UUID][2]int{closed.ID: {3, 3}, open.ID: {0, 0}}
	for id, counts := range want {
		seen, err := reader.Message(w.as(w.bob), id)
		if err != nil {
			t.Fatal(err)
		}
		p := seen.Interaction.Poll
		if p.Voters != counts[0] || p.Options[1].Votes != counts[1] || p.CountsShown != (counts[0] > 0) {
			t.Errorf("the work role sees %+v, want %d voters and %d for Green", p, counts[0], counts[1])
		}
	}
	for _, table := range []string{"anonymous_polls", "poll_voters", "poll_counters", "poll_choices"} {
		_, err := workPool.Pool().Exec(t.Context(), `SELECT * FROM chat.`+table)
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("the work role read chat.%s: %v", table, err)
		}
	}
	sealed := idsIn(t, workPool, `SELECT message_id FROM chat.sealed_poll_tallies`)
	if !slices.Equal(sealed, []uuid.UUID{closed.ID}) {
		t.Errorf("the work role's view of sealed tallies holds %v, want only the closed poll", sealed)
	}
}

// idsIn are the ids query reads on pool.
func idsIn(t *testing.T, pool *pgxbackend.Pool, query string) []uuid.UUID {
	t.Helper()
	rows, err := pool.Pool().Query(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		err := rows.Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

// What the database keeps of an open changeable vote links no voter
// without SECRETS_KEK: the secret is sealed, and no filed key is a hash
// of the stored bytes and a voter, so a dump, a WAL file or a base backup
// alone does not tell who chose what.
func TestTheDatabaseAloneLinksNoOpenAnonymousVote(t *testing.T) {
	w := newPollWorld(t)
	m := w.anonymousPoll(t, chat.VotesChangeable)
	err := w.voteAs(w.bob, m, false, "1")
	if err != nil {
		t.Fatal(err)
	}
	var stored, key []byte
	err = w.pool.Pool().QueryRow(t.Context(), `SELECT p.secret, c.voter_key FROM chat.anonymous_polls p
		JOIN chat.poll_choices c USING (message_id) WHERE p.message_id = $1`, m.ID).Scan(&stored, &key)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, stored)
	mac.Write(w.bob[:])
	hashed := sha256.Sum256(append(slices.Clone(stored), w.bob[:]...))
	if len(stored) <= 32 || bytes.Equal(key, mac.Sum(nil)) || bytes.Equal(key, hashed[:]) {
		t.Errorf("the stored secret (%d bytes) derives bob's key", len(stored))
	}
}

// An erasure and a closing at once: the second waits for the first, and
// the voters closing shows count the erased vote, as its choice does.
func TestAnErasureAndAClosingAtOnceCountTheErasedVote(t *testing.T) {
	for name, erasureFirst := range map[string]bool{"erasure first": true, "closing first": false} {
		t.Run(name, func(t *testing.T) { eraseAndClose(t, erasureFirst) })
	}
}

func eraseAndClose(t *testing.T, erasureFirst bool) {
	w := newPollWorld(t)
	m := w.anonymousPoll(t, chat.VotesChangeable)
	for _, id := range []uuid.UUID{w.ada, w.bob, w.cyd} {
		err := w.voteAs(id, m, false, "2")
		if err != nil {
			t.Fatal(err)
		}
	}
	// The first runs on the stall, which stops it with its locks held.
	s, _, stalledButtons := w.stalledAt(t, &stall{Store: w.store, atSeal: true})
	closer, eraser := stalledButtons, chat.Store(w.store)
	if erasureFirst {
		closer, eraser = w.buttons, s
	}
	closing := func() error {
		_, err := closer.UpdateInteraction(w.as(w.ada), m.ID, chat.InteractionChange{Close: true})
		return err
	}
	erasure := func() error { return w.erase(t.Context(), eraser, w.bob, nil) }
	first, second := closing, erasure
	if erasureFirst {
		first, second = erasure, closing
	}
	for _, err := range both(t, w, s, first, second) {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := w.rowsOf(t, m)
	if got.filed != 0 || got.secret || got.counters["2"] != 3 || slices.Contains(got.voters, w.bob) {
		t.Errorf("after both: %+v, want 3 counted and bob gone", got)
	}
	p := must(w.service.Message(w.as(w.cyd), m.ID))(t).Interaction.Poll
	if p.Voters != 3 || p.Options[1].Votes != 3 {
		t.Errorf("cyd sees %d voters, %d for Green; want 3 and 3", p.Voters, p.Options[1].Votes)
	}
}

// An erasure locks every anonymous poll its person voted on before it
// changes anything, even one where a hold keeps their vote and it changes
// nothing: what it read of the poll, open and its secret, holds until it
// commits, and a closing waits for it.
func TestAnErasureLocksThePollsItsPersonVotedOn(t *testing.T) {
	w := newPollWorld(t)
	m := w.anonymousPoll(t, chat.VotesFinal)
	for _, id := range []uuid.UUID{w.ada, w.bob, w.cyd} {
		err := w.voteAs(id, m, false, "2")
		if err != nil {
			t.Fatal(err)
		}
	}
	s, _, _ := w.stalledAt(t, &stall{Store: w.store, atSeal: true})
	erasure := func() error {
		return w.erase(t.Context(), s, w.bob, chat.Held{w.hold})
	}
	closing := func() error {
		_, err := w.buttons.UpdateInteraction(w.as(w.ada), m.ID, chat.InteractionChange{Close: true})
		return err
	}
	for _, err := range both(t, w, s, erasure, closing) {
		if err != nil {
			t.Fatal(err)
		}
	}
	p := must(w.service.Message(w.as(w.cyd), m.ID))(t).Interaction.Poll
	if p.Voters != 3 || p.Options[1].Votes != 3 {
		t.Errorf("cyd sees %d voters, %d for Green; want 3 and 3", p.Voters, p.Options[1].Votes)
	}
}

// An anonymous poll whose every voter was erased still has votes, open
// or closed: its question stays, as the work role reads too.
func TestAnAnonymousPollKeepsItsVotesPastItsVotersErasure(t *testing.T) {
	w := newPollWorld(t)
	open, closed := w.anonymousPoll(t, chat.VotesFinal), w.anonymousPoll(t, chat.VotesChangeable)
	for _, m := range []chat.MessageView{open, closed} {
		err := w.voteAs(w.bob, m, false, "1")
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := w.buttons.UpdateInteraction(w.as(w.ada), closed.ID, chat.InteractionChange{Close: true})
	if err != nil {
		t.Fatal(err)
	}
	err = w.erase(t.Context(), w.store, w.bob, nil)
	if err != nil {
		t.Fatal(err)
	}
	work := postgres.NewStore(testdb.Pool(t, w.db, "aiyori_work"), outbox.NewWriter(outbox.Table(w.pool), nil))
	for _, m := range []chat.MessageView{open, closed} {
		voted, err := work.AnonymousPollHasVotes(t.Context(), m.ID)
		if err != nil || !voted {
			t.Errorf("%s: has votes %v, %v; want true", m.ID, voted, err)
		}
	}
}

// Closing every open anonymous poll, as a rollback does, seals each and
// leaves an open-ballot poll open.
func TestClosingEveryAnonymousPollAgainstPostgreSQL(t *testing.T) {
	w := newPollWorld(t)
	anonymous := w.anonymousPoll(t, chat.VotesChangeable)
	open := must(w.posts.Post(w.as(w.ada), w.channel, chat.NewMessage{Markdown: "Which room?", Poll: &chat.NewPoll{
		Options: []string{"A", "B"},
	}}))(t)
	for _, m := range []chat.MessageView{anonymous, open} {
		err := w.voteAs(w.bob, m, false, "1")
		if err != nil {
			t.Fatal(err)
		}
	}
	n, err := w.round.CloseAnonymous(t.Context())
	if err != nil || n != 1 {
		t.Fatalf("closed %d, %v; want the anonymous poll", n, err)
	}
	got := w.rowsOf(t, anonymous)
	if got.filed != 0 || got.secret || got.counters["1"] != 1 {
		t.Errorf("the anonymous poll keeps %+v", got)
	}
	still := must(w.service.Message(w.as(w.bob), open.ID))(t)
	if still.Interaction.ClosedAt != nil {
		t.Error("the open-ballot poll closed")
	}
}
