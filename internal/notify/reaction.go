// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import (
	"slices"
	"time"
	"uuid"
)

// Reactions is how a person hears of reactions to their own messages:
// not at all, as one entry per message in their Activity, or there and
// by web push.
type Reactions string

// The choices; ReactionsActivity until the person chooses.
const (
	ReactionsOff      Reactions = "off"
	ReactionsActivity Reactions = "activity"
	ReactionsPush     Reactions = "push"
)

// Valid reports whether r is one of the choices.
func (r Reactions) Valid() bool {
	return r == ReactionsOff || r == ReactionsActivity || r == ReactionsPush
}

// Reaction is one emoji on a message, as chat keeps it, with whether an
// assistant gave it (Conversations.Reactions).
type Reaction struct {
	UserID    uuid.UUID
	Emoji     string
	At        time.Time
	Assistant bool
}

// Counted are the reactions the person's entry about their message is
// made of: never their own, and an assistant's only when they chose so
// (Settings.AssistantReactions), as observe mode may react to much.
func Counted(reactions []Reaction, st Settings) []Reaction {
	return slices.DeleteFunc(slices.Clone(reactions), func(r Reaction) bool {
		return r.UserID == st.UserID || r.Assistant && !st.AssistantReactions
	})
}

// Newest is the reaction given last; the zero Reaction for none.
func Newest(reactions []Reaction) Reaction {
	var out Reaction
	for _, r := range reactions {
		if r.At.After(out.At) {
			out = r
		}
	}
	return out
}

// Reacted is what an entry about reactions shows: the emoji, each once in
// the order first given, and who reacted, each once, the last first. It
// names people and emoji, never the message.
type Reacted struct {
	Emoji  []string
	People []uuid.UUID
}

// Summarize is the entry of the counted reactions.
func Summarize(counted []Reaction) Reacted {
	out := Reacted{Emoji: []string{}, People: []uuid.UUID{}}
	byTime := slices.Clone(counted)
	slices.SortStableFunc(byTime, func(a, b Reaction) int { return a.At.Compare(b.At) })
	for _, r := range byTime {
		if !slices.Contains(out.Emoji, r.Emoji) {
			out.Emoji = append(out.Emoji, r.Emoji)
		}
	}
	for _, r := range slices.Backward(byTime) {
		if !slices.Contains(out.People, r.UserID) {
			out.People = append(out.People, r.UserID)
		}
	}
	return out
}

// ReactionRequestID is the id of the requests about the reactions to a
// message for its author, which is also their entry's: one per message
// (DerivedID).
func ReactionRequestID(messageID, authorID uuid.UUID) uuid.UUID {
	return DerivedID(messageID, "reaction", authorID)
}
