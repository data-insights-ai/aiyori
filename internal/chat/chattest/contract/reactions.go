// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// reactionsCases are what a reactions.Store holds of reactions.
var reactionsCases = cases{
	{"a reaction is stored once per person and emoji, and removed", storedReactions},
	{"reactions are listed oldest first and deleted with their message", listedReactions},
}

func react(t *testing.T, s Store, messageID, userID uuid.UUID, emoji string, minute int) bool {
	t.Helper()
	return must(s.InsertReaction(t.Context(), chat.Reaction{MessageID: messageID, Emoji: emoji, UserID: userID, CreatedAt: at(minute)}))(t)
}

func storedReactions(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	m := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	if !react(t, s, m.ID, bob, "👍", 3) || react(t, s, m.ID, bob, "👍", 4) {
		t.Error("a reaction is stored once")
	}
	react(t, s, m.ID, ada, "🎉", 5)
	react(t, s, m.ID, ada, "👍", 6)
	if got, err := s.ReactionEmoji(ctx, m.ID); err != nil || !sameStrings(got, []string{"👍", "🎉"}) {
		t.Errorf("emoji: %v, %v", got, err)
	}
	if deleted, err := s.DeleteReaction(ctx, m.ID, "🎉", ada); err != nil || !deleted {
		t.Errorf("deleted: %v, %v", deleted, err)
	}
	if deleted, err := s.DeleteReaction(ctx, m.ID, "🎉", ada); err != nil || deleted {
		t.Errorf("deleted again: %v, %v", deleted, err)
	}
	if got := must(s.ReactionEmoji(ctx, m.ID))(t); !slices.Equal(got, []string{"👍"}) {
		t.Errorf("emoji after the delete: %v", got)
	}
}

func listedReactions(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	m, other, none := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2)
	react(t, s, m.ID, bob, "👍", 4)
	react(t, s, m.ID, ada, "👍", 3)
	react(t, s, other.ID, ada, "🎉", 5)
	got := must(s.ReactionsOf(ctx, []uuid.UUID{m.ID, other.ID, none.ID}))(t)
	if len(got) != 2 || len(got[m.ID]) != 2 || got[m.ID][0].UserID != ada || got[m.ID][1].UserID != bob ||
		!got[m.ID][1].CreatedAt.Equal(at(4)) || len(got[other.ID]) != 1 {
		t.Errorf("reactions, oldest first: %+v", got)
	}
	if err := s.DeleteReactionsOfMessage(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if got := must(s.ReactionsOf(ctx, []uuid.UUID{m.ID, other.ID}))(t); len(got) != 1 || len(got[other.ID]) != 1 {
		t.Errorf("after deleting the message's: %+v", got)
	}
}

// sameStrings says a and b hold the same strings, in any order.
func sameStrings(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// acknowledgingCases are what an acknowledging.Store holds of who
// acknowledged a message.
var acknowledgingCases = cases{
	{"an acknowledgement is stored once per person, listed first first and removed", acknowledgements},
}

func acknowledgements(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	m, other, none := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2)
	ack := func(messageID, userID uuid.UUID, minute int) bool {
		t.Helper()
		return must(s.InsertAcknowledgement(ctx, chat.Acknowledgement{MessageID: messageID, UserID: userID, At: at(minute)}))(t)
	}
	if !ack(m.ID, bob, 4) || ack(m.ID, bob, 5) {
		t.Error("an acknowledgement is stored once")
	}
	ack(m.ID, ada, 3)
	ack(other.ID, ada, 6)
	got := must(s.AcknowledgementsOf(ctx, []uuid.UUID{m.ID, other.ID, none.ID}))(t)
	if len(got) != 2 || len(got[m.ID]) != 2 || got[m.ID][0].UserID != ada || got[m.ID][1].UserID != bob || !got[m.ID][1].At.Equal(at(4)) {
		t.Errorf("the first first: %+v", got)
	}
	if deleted, err := s.DeleteAcknowledgement(ctx, m.ID, ada); err != nil || !deleted {
		t.Errorf("deleted: %v, %v", deleted, err)
	}
	if deleted, err := s.DeleteAcknowledgement(ctx, m.ID, ada); err != nil || deleted {
		t.Errorf("deleted again: %v, %v", deleted, err)
	}
	if err := s.DeleteAcknowledgementsOfMessage(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if got := must(s.AcknowledgementsOf(ctx, []uuid.UUID{m.ID, other.ID}))(t); len(got) != 1 || len(got[m.ID]) != 1 || got[m.ID][0].UserID != bob {
		t.Errorf("after the deletes: %+v", got)
	}
}
