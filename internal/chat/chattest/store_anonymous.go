// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"crypto/sha256"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// anonymousPoll is what the postgres store keeps of an anonymous poll in
// chat.anonymous_polls and the tables beside it: while it is open its
// votes only under keys, no voter.
type anonymousPoll struct {
	secret   string // from the first vote until closing
	closed   bool   // sealed: voters and closedVoters are what readers see
	voters   map[uuid.UUID]bool
	counters map[string]int
	// choices are the votes by key: a changeable choice, or nil, a final
	// vote's marker.
	choices map[[sha256.Size]byte][]string
	// closedVoters is how many voted at closing, those erased included.
	closedVoters int
	// erased is how many votes an erasure removed while it was open.
	erased int
}

func (a anonymousPoll) clone() anonymousPoll {
	a.voters, a.counters, a.choices = maps.Clone(a.voters), maps.Clone(a.counters), maps.Clone(a.choices)
	return a
}

// tally is what readers see of a: nothing while open; at closing the
// voters and, from chat.CountsFrom on, the counts.
func (a anonymousPoll) tally() (voters int, counts map[string]int) {
	if !a.closed {
		return 0, nil
	}
	if a.closedVoters >= chat.CountsFrom {
		counts = maps.Clone(a.counters)
	}
	return a.closedVoters, counts
}

func cloneAnonymous(m map[uuid.UUID]anonymousPoll) map[uuid.UUID]anonymousPoll {
	out := make(map[uuid.UUID]anonymousPoll, len(m))
	for id, a := range m {
		out[id] = a.clone()
	}
	return out
}

// key is userID's key in a: nothing without the secret.
func (a anonymousPoll) key(userID uuid.UUID) ([sha256.Size]byte, bool) {
	return sha256.Sum256(append([]byte(a.secret), userID[:]...)), a.secret != ""
}

// voted reports whether userID voted on a.
func (a anonymousPoll) voted(userID uuid.UUID) bool {
	if a.closed {
		return a.voters[userID]
	}
	k, ok := a.key(userID)
	_, marked := a.choices[k]
	return ok && marked
}

// fold adds a's filed choices among keys (all for nil) to its counters
// and deletes them.
func (a anonymousPoll) fold(keep func([sha256.Size]byte) bool) {
	for k, selected := range a.choices {
		if keep != nil && keep(k) {
			continue
		}
		for _, v := range selected {
			a.counters[v]++
		}
		delete(a.choices, k)
	}
}

// changeAnonymous changes the anonymous poll of messageID under the lock.
func (s *Store) changeAnonymous(messageID uuid.UUID, change func(*anonymousPoll) error) error {
	defer s.lock()()
	a, ok := s.data.anonymous[messageID]
	if !ok {
		return chat.ErrNotFound
	}
	if err := change(&a); err != nil {
		return err
	}
	s.data.anonymous[messageID] = a
	return nil
}

// AnonymousTallies implements chat.Store.
func (s *Store) AnonymousTallies(_ context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]chat.Tally, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.Tally{}
	for _, id := range ids {
		if a, ok := s.data.anonymous[id]; ok {
			voters, counts := a.tally()
			out[id] = chat.Tally{Voters: voters, Counts: counts, CountsShown: counts != nil, Voted: a.voted(caller)}
		}
	}
	return out, nil
}

// AnonymousPollHasVotes implements chat.Store.
func (s *Store) AnonymousPollHasVotes(_ context.Context, messageID uuid.UUID) (bool, error) {
	defer s.lock()()
	a := s.data.anonymous[messageID]
	return len(a.choices) > 0 || len(a.voters) > 0 || a.erased > 0 || a.closedVoters > 0, nil
}

// FileVote implements polls.BallotBox.
func (s *Store) FileVote(_ context.Context, messageID, userID uuid.UUID, selected []string, replace bool) (bool, error) {
	added := false
	err := s.changeAnonymous(messageID, func(a *anonymousPoll) error {
		if a.closed {
			return chat.ErrConflict
		}
		if a.secret == "" {
			a.secret = uuid.NewV4().String()
		}
		k, _ := a.key(userID)
		_, had := a.choices[k]
		added = !had
		if added || replace {
			a.choices[k] = slices.Clone(selected)
		}
		return nil
	})
	return added, err
}

// CountChoice implements polls.BallotBox.
func (s *Store) CountChoice(_ context.Context, messageID uuid.UUID, selected []string) error {
	return s.changeAnonymous(messageID, func(a *anonymousPoll) error {
		for _, v := range slices.Compact(slices.Sorted(slices.Values(selected))) {
			a.counters[v]++
		}
		return nil
	})
}

// SealPoll implements polls.BallotBox.
func (s *Store) SealPoll(_ context.Context, messageID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	return s.seal(messageID), nil
}

// seal is SealPoll under the lock: who voted derived from the poll's
// conversation's members, the filed choices counted, the secret gone,
// how many voted kept.
func (s *Store) seal(messageID uuid.UUID) []uuid.UUID {
	a, ok := s.data.anonymous[messageID]
	if !ok {
		return nil
	}
	if !a.closed {
		a.voters = map[uuid.UUID]bool{}
		for _, id := range s.candidates(messageID) {
			if a.voted(id) {
				a.voters[id] = true
			}
		}
		a.closed, a.closedVoters = true, len(a.choices)+a.erased
		a.fold(nil)
		a.secret = ""
		s.data.anonymous[messageID] = a
	}
	return slices.SortedFunc(maps.Keys(a.voters), uuid.UUID.Compare)
}

// candidates are who may have voted on the poll of messageID: its
// conversation's members.
func (s *Store) candidates(messageID uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	for key := range s.data.members {
		if key[0] == s.data.messages[messageID].ChannelID {
			out = append(out, key[1])
		}
	}
	return out
}

// derivedVoters is who voted on the poll of messageID: as closing wrote
// them, or while open as the api derives them; the caller holds the lock.
func (s *Store) derivedVoters(messageID uuid.UUID) []uuid.UUID {
	a := s.data.anonymous[messageID]
	if a.closed {
		return slices.SortedFunc(maps.Keys(a.voters), uuid.UUID.Compare)
	}
	var out []uuid.UUID
	for _, id := range s.candidates(messageID) {
		if a.voted(id) {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out
}

// ChoicesOf lists what the anonymous poll of messageID keeps: who voted
// (derived while it is open), its counters and how many votes are filed
// under keys, and whether its secret is left, for a test that no row
// links voter and choice.
func (s *Store) ChoicesOf(messageID uuid.UUID) (voters []uuid.UUID, counters map[string]int, filed int, secret bool) {
	defer s.lock()()
	a := s.data.anonymous[messageID]
	return s.derivedVoters(messageID), maps.Clone(a.counters), len(a.choices), a.secret != ""
}

// eraseVotes removes userID's votes: on an open poll their choice joins
// the counters, counted as erased; on a closed one their name goes; but
// where held keeps it. The caller holds the lock.
func (s *Store) eraseVotes(userID uuid.UUID, held chat.Held) {
	for id, a := range s.data.anonymous {
		if s.covers(s.data.messages[id], held) {
			continue
		}
		if a.closed {
			delete(a.voters, userID)
			continue
		}
		if k, ok := a.key(userID); ok {
			if _, voted := a.choices[k]; voted {
				a.fold(func(other [sha256.Size]byte) bool { return other != k })
				a.erased++
				s.data.anonymous[id] = a
			}
		}
	}
}

// OpenAnonymousPolls implements polls.Store.
func (s *Store) OpenAnonymousPolls(_ context.Context, limit int) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for id, p := range s.data.polls {
		if p.Anonymous() && p.ClosedAt == nil {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out[:min(limit, len(out))], nil
}

// votedBy lists the anonymous polls of messages not deleted that userID
// voted on; the caller holds the lock.
func (s *Store) votedBy(userID uuid.UUID) []records.PollVote {
	var out []records.PollVote
	for id, a := range s.data.anonymous {
		if m := s.data.messages[id]; a.voted(userID) && !m.Deleted() {
			out = append(out, records.PollVote{MessageID: id, ChannelID: m.ChannelID})
		}
	}
	for id, box := range s.data.blind.boxes {
		m := s.data.messages[id]
		if !m.Deleted() && slices.ContainsFunc(box.tokens, func(t chat.BallotToken) bool { return t.UserID == userID }) {
			out = append(out, records.PollVote{MessageID: id, ChannelID: m.ChannelID})
		}
	}
	slices.SortFunc(out, func(a, b records.PollVote) int { return a.MessageID.Compare(b.MessageID) })
	return out
}

// HeldAnonymousPolls implements chat.Store.
func (s *Store) HeldAnonymousPolls(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]*records.AnonymousPoll, error) {
	defer s.lock()()
	out := map[uuid.UUID]*records.AnonymousPoll{}
	for _, id := range ids {
		if a, ok := s.data.anonymous[id]; ok {
			_, counts := a.tally()
			out[id] = &records.AnonymousPoll{Counts: counts, Voters: s.derivedVoters(id)}
		}
		if _, ok := s.data.blind.boxes[id]; ok {
			out[id] = s.heldBallots(id)
		}
	}
	return out, nil
}
