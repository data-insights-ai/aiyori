// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls_test

import (
	"context"
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
)

// A poll's question stays as its voters read it: its sender edits it
// until the first vote, not after.
func TestAPollsQuestionIsNotEditedOnceVoted(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.bob, "Where do we meet?", chat.NewPoll{Options: []string{"Vienna", "Graz"}})
	text := "Where do we meet on Friday?"
	if _, err := h.Messages.Edit(h.bob, m.ID, &text); err != nil {
		t.Fatalf("an edit before the first vote: %v", err)
	}
	if _, err := h.vote(h.cyd, m, false, "1"); err != nil {
		t.Fatal(err)
	}
	text = "Where do we not meet?"
	if _, err := h.Messages.Edit(h.bob, m.ID, &text); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("an edit after a vote: %v, want conflict", err)
	}
}

// An anonymous poll's question stays too once someone voted, though
// nobody sees a count while it is open.
func TestAnAnonymousPollsQuestionIsNotEditedOnceVoted(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.bob, "Where do we meet?", anonymous(chat.VotesChangeable))
	_, err := h.vote(h.cyd, m, false, "1")
	if err != nil {
		t.Fatal(err)
	}
	text := "Where do we not meet?"
	_, err = h.Messages.Edit(h.bob, m.ID, &text)
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("an edit after a vote: %v, want conflict", err)
	}
	// Its only voter erased, the vote still counts and the question stays.
	err = h.Store.ErasePersonal(t.Context(), h.cydID, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.Messages.Edit(h.bob, m.ID, &text)
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("an edit after its only voter was erased: %v, want conflict", err)
	}
}

// An anonymous poll's outcome is its tally as closing sealed it: from
// three voters the counts and a winner, with fewer how many voted and no
// winner.
func TestAnAnonymousPollsOutcomeIsItsSealedTally(t *testing.T) {
	h := newHarness(t)
	people, _ := h.voters(1)
	for _, c := range []struct {
		voters []context.Context
		won    bool
	}{{[]context.Context{h.bob, h.cyd, people[0]}, true}, {[]context.Context{h.bob, h.cyd}, false}} {
		m := h.poll(h.ada, "Which color?", anonymous(chat.VotesChangeable))
		for _, ctx := range c.voters {
			_, err := h.vote(ctx, m, false, "2")
			if err != nil {
				t.Fatal(err)
			}
		}
		_, err := h.forms.UpdateInteraction(h.ada, m.ID, chat.InteractionChange{Close: true})
		if err != nil {
			t.Fatal(err)
		}
		got, err := h.polls.Outcome(t.Context(), m.ID)
		if err != nil {
			t.Fatal(err)
		}
		winner, ok := got.Winner()
		if got.Voters != len(c.voters) || ok != c.won || c.won && (winner.Value != "2" || got.Options[1].Votes != 3) {
			t.Errorf("%d voters: outcome %+v, winner %+v %v", len(c.voters), got, winner, ok)
		}
	}
}

// A ballot that is not open (anonymous, POLL-2) names no winner from
// fewer than three voters, so no decision points to how one voted.
func TestASecretBallotOfFewVotersHasNoWinner(t *testing.T) {
	options := []chat.PollOption{{Value: "1", Label: "Yes", Votes: 2}, {Value: "2", Label: "No"}}
	few := polls.Outcome{Ballot: "anonymous", Options: options, Voters: 2}
	if _, ok := few.Winner(); ok {
		t.Error("an anonymous poll of two voters has a winner")
	}
	enough := few
	enough.Voters, enough.Options[0].Votes = 3, 3
	if w, ok := enough.Winner(); !ok || w.Label != "Yes" {
		t.Errorf("an anonymous poll of three voters: %+v %v", w, ok)
	}
	open := few
	open.Ballot, open.Voters, open.Options[0].Votes = chat.BallotOpen, 1, 1
	if _, ok := open.Winner(); !ok {
		t.Error("an open poll of one voter has no winner")
	}
}

// A poll's outcome, read with no caller (memory hears poll.closed): its
// message, the options with their counts, the option with the most votes
// and the autonomy in effect in its channel. A tie or no vote has no
// winner; a message that is no poll has no outcome.
func TestAPollsOutcomeIsReadWithoutACaller(t *testing.T) {
	h := newHarness(t)
	m := h.poll(h.bob, "Where do we meet?", chat.NewPoll{Options: []string{"Vienna", "Graz"}})
	if _, err := h.vote(h.bob, m, false, "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.vote(h.cyd, m, false, "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.vote(h.ada, m, false, "1"); err != nil {
		t.Fatal(err)
	}
	got, err := h.polls.Outcome(t.Context(), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	winner, ok := got.Winner()
	if got.Message.ID != m.ID || got.Message.AuthorID != h.bobID || len(got.Options) != 2 || got.Options[1].Votes != 2 || !ok || winner.Label != "Graz" {
		t.Errorf("outcome %+v, winner %+v %v", got, winner, ok)
	}
	if got.Autonomy == "" || !got.RecordsDecision || got.Encrypted {
		t.Errorf("outcome %+v, want the channel's autonomy and a decision to record", got)
	}

	tie := h.poll(h.bob, "Retro?", chat.NewPoll{Options: []string{"Yes", "No"}})
	if _, err := h.vote(h.bob, tie, false, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.vote(h.cyd, tie, false, "2"); err != nil {
		t.Fatal(err)
	}
	none := h.poll(h.bob, "Lunch?", chat.NewPoll{Options: []string{"Yes", "No"}})
	for _, id := range []chat.MessageView{tie, none} {
		got, err := h.polls.Outcome(t.Context(), id.ID)
		if _, ok := got.Winner(); err != nil || ok {
			t.Errorf("%q: %+v, %v; want no winner", id.Markdown, got.Options, err)
		}
	}

	text, err := h.Messages.Post(h.bob, h.channel, chat.NewMessage{Markdown: "No poll"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.polls.Outcome(t.Context(), text.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a message that is no poll: %v, want not found", err)
	}
}
