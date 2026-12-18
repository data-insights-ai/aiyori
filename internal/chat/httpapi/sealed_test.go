// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"errors"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A sealed message's id is the browser's UUIDv7, which its ciphertext
// binds; a plain message takes none.
func TestASealedMessageNamesItsID(t *testing.T) {
	s := &chat.Sealed{Ciphertext: "x", Epoch: 1}
	v7, v4 := types.UUID(uuid.NewV7()), types.UUID(uuid.NewV4())
	if id, err := sealedID(s, &v7); err != nil || id != uuid.UUID(v7) {
		t.Errorf("a UUIDv7: %v, %v", id, err)
	}
	for name, c := range map[string]struct {
		s  *chat.Sealed
		id *types.UUID
	}{"none": {s, nil}, "a UUIDv4": {s, &v4}, "on a plain message": {nil, &v7}} {
		if _, err := sealedID(c.s, c.id); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if id, err := sealedID(nil, nil); err != nil || id != (uuid.UUID{}) {
		t.Errorf("plain: %v, %v", id, err)
	}
}

// A sealed poll comes in with its modes and closesAt only, and goes out
// with what the server knows of it.
func TestASealedPollCarriesItsModesOnly(t *testing.T) {
	if toNewSealedPoll(nil) != nil || toSealedPoll(nil) != nil {
		t.Error("a message that is no sealed poll has none")
	}
	votes, ballot := api.PollVotesFinal, api.PollBallotOpen
	in := toNewSealedPoll(&api.NewSealedPoll{Votes: &votes, Ballot: &ballot})
	if in.Votes != chat.VotesFinal || in.Ballot != chat.BallotOpen || in.ClosesAt != nil {
		t.Errorf("in %+v", in)
	}
	out := toSealedPoll(&chat.SealedPollView{Votes: chat.VotesFinal, Ballot: chat.BallotOpen, Voters: 2, Voted: true})
	if out.Votes != api.PollVotesFinal || out.Voters != 2 || !out.Voted || out.CanVote || out.CanChange {
		t.Errorf("out %+v", out)
	}
}
