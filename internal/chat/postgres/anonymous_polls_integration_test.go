// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"maps"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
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
		if err := voters.Scan(&id); err != nil {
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
		if err := counters.Scan(&v, &n); err != nil {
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
		if err := w.voteAs(id, m, false, value); err != nil {
			t.Fatal(err)
		}
	}
	before := w.rowsOf(t, m)
	if before.answers != 0 || votes == chat.VotesChangeable && (before.filed != 3 || !before.secret || len(before.counters) != 0) {
		t.Fatalf("before closing: %+v", before)
	}
	if open := must(w.service.Message(w.as(w.bob), m.ID))(t).Interaction.Poll; open.CountsShown || open.Voters != 0 || open.Options[1].Votes != 0 {
		t.Errorf("before closing bob sees %+v, want nothing counted", open)
	}
	if _, err := w.buttons.UpdateInteraction(w.as(w.ada), m.ID, chat.InteractionChange{Close: true}); err != nil {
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
	if err := w.voteAs(w.bob, m, false, "1"); err != nil {
		t.Fatal(err)
	}
	if err := w.posts.Delete(w.as(w.ada), m.ID); err != nil {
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
		if err := w.voteAs(id, m, false, "3"); err != nil {
			t.Fatal(err)
		}
	}
	d := must(w.kept.PersonalDataOf(t.Context(), w.bob))(t)
	if len(d.Voted) != 1 || d.Voted[0].MessageID != m.ID || d.Voted[0].ChannelID != w.channel || len(d.Answers) != 0 {
		t.Errorf("bob's export: %+v, %+v", d.Voted, d.Answers)
	}
	erase := func(id uuid.UUID, held chat.Held) {
		t.Helper()
		err := w.store.InTx(t.Context(), func(ctx context.Context, tx chat.Store) error {
			return tx.(interface {
				ErasePersonal(context.Context, uuid.UUID, chat.Held) error
			}).ErasePersonal(ctx, id, held)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	erase(w.bob, chat.Held{w.hold})
	erase(w.cyd, nil)
	got := w.rowsOf(t, m)
	if got.filed != 0 || got.counters["3"] != 2 || !slices.Equal(got.voters, []uuid.UUID{w.bob}) {
		t.Errorf("after the erasures: %+v, want both choices counted and only the held voter", got)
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
	if got := w.rowsOf(t, m); got.filed != 0 || got.secret || got.counters["2"] != 1 || !slices.Equal(got.voters, []uuid.UUID{w.bob}) {
		t.Errorf("after both: %+v", got)
	}
}
