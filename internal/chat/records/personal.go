// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
)

// PersonalData is what chat keeps of a person besides their messages and
// reactions, for their export: the channels they are in with their role,
// their status, what they saved and pinned, the channels they post in as a
// named poster, the files they uploaded that
// are not deleted and their answers to buttons and forms.
type PersonalData struct {
	Memberships []chat.Member
	// Through are, by channel, the linked groups a membership came
	// through; HandRemovals the channels they were taken out of by hand,
	// and when (docs/explanation/user-groups.md).
	Through      map[uuid.UUID][]uuid.UUID
	HandRemovals []HandRemoval
	// Status is nil when they set none.
	Status *presence.Status
	Saved  []MessageMark
	Pins   []MessageMark
	// Acknowledged are the messages they acknowledged, and when.
	Acknowledged []MessageMark
	Files        []chat.Attachment
	// Answers are their answers to buttons and forms, with the values.
	Answers []chat.InteractionAnswer
	// Voted are the anonymous polls they voted on: neither what nor when,
	// which nothing keeps beside them (docs/explanation/documents-and-polls.md).
	Voted []PollVote
	// Ballots are their ballots on sealed polls, as their device sealed
	// them, with when cast.
	Ballots []Ballot
	// Posting are the announcement channels whose poster list names them,
	// and since when.
	Posting []PosterMark
}

// PollVote is an anonymous poll a person voted on.
type PollVote struct {
	MessageID uuid.UUID
	ChannelID uuid.UUID
}

// Ballot is a person's ballot on a sealed poll of the channel.
type Ballot struct {
	chat.SealedBallot
	ChannelID uuid.UUID
}

// HandRemoval is a channel a person was taken out of by hand, and when.
type HandRemoval struct {
	ChannelID uuid.UUID
	At        time.Time
}

// PosterMark is a channel whose poster list names a person, and since when.
type PosterMark struct {
	ChannelID uuid.UUID
	Since     time.Time
}

// MessageMark is a message a person saved or pinned, and when.
type MessageMark struct {
	MessageID uuid.UUID
	ChannelID uuid.UUID
	At        time.Time
}

// PersonalDataOf returns it. It checks no caller; compliance does
// (docs/adr/0016-retention-and-personal-data.md).
func (s *Service) PersonalDataOf(ctx context.Context, userID uuid.UUID) (PersonalData, error) {
	d, err := s.store.PersonalData(ctx, userID)
	if err != nil {
		return PersonalData{}, fmt.Errorf("read personal data: %w", err)
	}
	return d, nil
}
