// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"bytes"
	"context"
	"encoding/base64"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// InsertSealedPoll implements chat.Store.
func (s *Store) InsertSealedPoll(_ context.Context, p chat.SealedPoll) error {
	defer s.lock()()
	s.data.sealedPolls[p.MessageID] = p
	return nil
}

// SealedPollsOf implements chat.Store.
func (s *Store) SealedPollsOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]chat.SealedPoll, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.SealedPoll{}
	for _, id := range ids {
		if p, ok := s.data.sealedPolls[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

// BallotCounts implements chat.Store.
func (s *Store) BallotCounts(_ context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]chat.BallotCount, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.BallotCount{}
	for _, b := range s.data.ballots {
		if slices.Contains(ids, b.MessageID) {
			n := out[b.MessageID]
			n.Voters++
			n.Voted = n.Voted || b.UserID == caller
			out[b.MessageID] = n
		}
	}
	for _, id := range ids {
		box, ok := s.data.blind.boxes[id]
		if !ok {
			continue
		}
		n := chat.BallotCount{Voted: slices.ContainsFunc(box.tokens, func(t chat.BallotToken) bool { return t.UserID == caller })}
		if s.data.sealedPolls[id].ClosedAt != nil {
			n.Voters = len(box.ballots)
		}
		out[id] = n
	}
	return out, nil
}

// DeleteSealedPoll implements chat.Store.
func (s *Store) DeleteSealedPoll(_ context.Context, messageID uuid.UUID) error {
	defer s.lock()()
	delete(s.data.sealedPolls, messageID)
	delete(s.data.blind.boxes, messageID)
	s.data.ballots = slices.DeleteFunc(s.data.ballots, func(b chat.SealedBallot) bool { return b.MessageID == messageID })
	return nil
}

// SealedPollForUpdate implements polls.Store.
func (s *Store) SealedPollForUpdate(_ context.Context, messageID uuid.UUID) (chat.SealedPoll, error) {
	defer s.lock()()
	p, ok := s.data.sealedPolls[messageID]
	if !ok || p.Ballot == chat.BallotAnonymous {
		return chat.SealedPoll{}, chat.ErrNotFound
	}
	return p, nil
}

// CastSealedBallot implements polls.Store.
func (s *Store) CastSealedBallot(_ context.Context, b chat.SealedBallot, replace, keep bool) (bool, error) {
	defer s.lock()()
	n := slices.IndexFunc(s.data.ballots, func(x chat.SealedBallot) bool { return x.MessageID == b.MessageID && x.UserID == b.UserID })
	switch {
	case n < 0:
		s.data.ballots = append(s.data.ballots, b)
		return true, nil
	case !replace:
		return false, nil
	}
	if keep {
		old := s.data.ballots[n]
		old.ReplacedAt, old.Kept = b.CastAt, true
		s.data.kept.ballots = append(s.data.kept.ballots, old)
	}
	s.data.ballots[n] = b
	return true, nil
}

// MarkSealedPollClosed implements polls.Store.
func (s *Store) MarkSealedPollClosed(_ context.Context, messageID uuid.UUID, at time.Time) error {
	defer s.lock()()
	p, ok := s.data.sealedPolls[messageID]
	if !ok {
		return chat.ErrNotFound
	}
	if p.ClosedAt == nil {
		p.ClosedAt = &at
		s.data.sealedPolls[messageID] = p
	}
	return nil
}

// SealedBallotsAfter implements polls.Store.
func (s *Store) SealedBallotsAfter(_ context.Context, messageID, after uuid.UUID, limit int) ([]chat.SealedBallot, error) {
	defer s.lock()()
	return byVoterAfter(s.data.ballots, func(b chat.SealedBallot) (uuid.UUID, uuid.UUID) { return b.MessageID, b.UserID },
		messageID, after, limit), nil
}

// SealedBallotsOfMessages implements chat.Store.
func (s *Store) SealedBallotsOfMessages(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.SealedBallot, error) {
	defer s.lock()()
	return byMessage(s.data.ballots, ids, ballotKey), nil
}

func ballotKey(b chat.SealedBallot) (uuid.UUID, time.Time, uuid.UUID) {
	return b.MessageID, b.CastAt, b.UserID
}

// keepBallots moves the ballots of live that match into kept, marked as
// only a hold keeps them; the caller holds the lock.
func keepBallots(live, kept *[]chat.SealedBallot, match func(chat.SealedBallot) bool) {
	for _, b := range *live {
		if match(b) {
			b.Kept = true
			*kept = append(*kept, b)
		}
	}
	*live = slices.DeleteFunc(*live, match)
}

// SetEncrypted marks a channel end-to-end encrypted, for tests without
// the delivery service, which creating one needs.
func (s *Store) SetEncrypted(id uuid.UUID) {
	defer s.lock()()
	c := s.data.channels[id]
	c.Encrypted = true
	s.data.channels[id] = c
}

// ballotData is what the fake keeps of anonymous sealed polls beside
// sealedPolls: the unused keys by person, and each poll's box.
type ballotData struct {
	keys  map[uuid.UUID]madeKey
	boxes map[uuid.UUID]ballotBox
}

type madeKey struct {
	chat.BallotKey
	at time.Time
}

// ballotBox is a poll's key, its tokens and its ballots, each sorted by
// key as readers list them; erased counts tokens erased with their person.
type ballotBox struct {
	key     chat.BallotKey
	digest  []byte
	tokens  []chat.BallotToken
	ballots []chat.AnonymousBallot
	erased  int
}

func newBallotData() ballotData {
	return ballotData{keys: map[uuid.UUID]madeKey{}, boxes: map[uuid.UUID]ballotBox{}}
}

func (d ballotData) clone() ballotData {
	out := ballotData{keys: maps.Clone(d.keys), boxes: maps.Clone(d.boxes)}
	for id, b := range out.boxes {
		b.tokens, b.ballots = slices.Clone(b.tokens), slices.Clone(b.ballots)
		out.boxes[id] = b
	}
	return out
}

// InsertAnonymousPoll implements chat.Store.
func (s *Store) InsertAnonymousPoll(_ context.Context, p chat.PostedAnonymousPoll) (bool, error) {
	defer s.lock()()
	k, ok := s.data.blind.keys[p.Author]
	if !ok || k.ID != p.KeyID || !k.at.After(p.Since) {
		return false, nil
	}
	delete(s.data.blind.keys, p.Author)
	s.data.sealedPolls[p.MessageID] = p.SealedPoll
	s.data.blind.boxes[p.MessageID] = ballotBox{key: k.BallotKey, digest: p.Digest}
	return true, nil
}

// BallotKeyOf implements polls.BlindBox.
func (s *Store) BallotKeyOf(_ context.Context, userID uuid.UUID, since time.Time) (chat.BallotKey, error) {
	defer s.lock()()
	k, ok := s.data.blind.keys[userID]
	if !ok || !k.at.After(since) {
		return chat.BallotKey{}, chat.ErrNotFound
	}
	return chat.BallotKey{ID: k.ID, Public: k.Public}, nil
}

// DeleteBallotKeys implements polls.BlindBox.
func (s *Store) DeleteBallotKeys(_ context.Context, since time.Time) error {
	defer s.lock()()
	s.dropBallotKeys(since)
	return nil
}

func (s *Store) dropBallotKeys(since time.Time) {
	maps.DeleteFunc(s.data.blind.keys, func(_ uuid.UUID, k madeKey) bool { return !k.at.After(since) })
}

// InsertBallotKey implements polls.BlindBox.
func (s *Store) InsertBallotKey(_ context.Context, userID uuid.UUID, k chat.BallotKey, now, since time.Time) error {
	defer s.lock()()
	s.dropBallotKeys(since)
	if _, ok := s.data.blind.keys[userID]; ok {
		return chat.ErrConflict
	}
	s.data.blind.keys[userID] = madeKey{BallotKey: k, at: now}
	return nil
}

// AnonymousPollForUpdate implements polls.BlindBox.
func (s *Store) AnonymousPollForUpdate(_ context.Context, messageID uuid.UUID) (chat.SigningPoll, error) {
	defer s.lock()()
	box, ok := s.data.blind.boxes[messageID]
	if !ok {
		return chat.SigningPoll{}, chat.ErrNotFound
	}
	return chat.SigningPoll{SealedPoll: s.data.sealedPolls[messageID], Private: box.key.Private, Digest: box.digest}, nil
}

// AnonymousPollOf implements polls.BlindBox.
func (s *Store) AnonymousPollOf(_ context.Context, messageID uuid.UUID) (chat.BallotPoll, error) {
	defer s.lock()()
	box, ok := s.data.blind.boxes[messageID]
	m := s.data.messages[messageID]
	if !ok || m.Deleted() {
		return chat.BallotPoll{}, chat.ErrNotFound
	}
	return chat.BallotPoll{ChannelID: m.ChannelID, PublicKey: box.key.Public, Digest: box.digest}, nil
}

// AnonymousPollForBallot implements polls.BlindBox.
func (s *Store) AnonymousPollForBallot(_ context.Context, messageID uuid.UUID) (chat.SealedPoll, error) {
	defer s.lock()()
	if _, ok := s.data.blind.boxes[messageID]; !ok || s.data.messages[messageID].Deleted() {
		return chat.SealedPoll{}, chat.ErrNotFound
	}
	return s.data.sealedPolls[messageID], nil
}

// BallotTokenOf implements polls.BlindBox.
func (s *Store) BallotTokenOf(_ context.Context, messageID, userID uuid.UUID) (chat.BallotToken, error) {
	defer s.lock()()
	tokens := s.data.blind.boxes[messageID].tokens
	n := slices.IndexFunc(tokens, func(t chat.BallotToken) bool { return t.UserID == userID })
	if n < 0 {
		return chat.BallotToken{}, chat.ErrNotFound
	}
	return tokens[n], nil
}

// InsertBallotToken implements polls.BlindBox.
func (s *Store) InsertBallotToken(_ context.Context, t chat.BallotToken) error {
	defer s.lock()()
	box, ok := s.data.blind.boxes[t.MessageID]
	if !ok || slices.ContainsFunc(box.tokens, func(o chat.BallotToken) bool { return o.UserID == t.UserID }) {
		return chat.ErrConflict
	}
	box.tokens = append(box.tokens, t)
	slices.SortFunc(box.tokens, func(a, b chat.BallotToken) int { return a.UserID.Compare(b.UserID) })
	s.data.blind.boxes[t.MessageID] = box
	return nil
}

// CastAnonymousBallot implements polls.BlindBox.
func (s *Store) CastAnonymousBallot(_ context.Context, b chat.AnonymousBallot, changeable bool) (bool, error) {
	defer s.lock()()
	box := s.data.blind.boxes[b.MessageID]
	n := slices.IndexFunc(box.ballots, func(o chat.AnonymousBallot) bool { return bytes.Equal(o.Key, b.Key) })
	switch {
	case n < 0:
		box.ballots = append(box.ballots, b)
		slices.SortFunc(box.ballots, func(a, b chat.AnonymousBallot) int { return bytes.Compare(a.Key, b.Key) })
	case changeable && b.Revision > box.ballots[n].Revision:
		box.ballots[n] = b
	default:
		return b.Revision == box.ballots[n].Revision && bytes.Equal(b.Signature, box.ballots[n].Signature), nil
	}
	s.data.blind.boxes[b.MessageID] = box
	return true, nil
}

// DueAnonymousPolls implements polls.BlindBox.
func (s *Store) DueAnonymousPolls(_ context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for id := range s.data.blind.boxes {
		if p := s.data.sealedPolls[id]; p.ClosedAt == nil && p.Closed(now) && len(out) < limit {
			out = append(out, id)
		}
	}
	return out, nil
}

// CloseAnonymousPoll implements polls.BlindBox.
func (s *Store) CloseAnonymousPoll(_ context.Context, messageID uuid.UUID, at time.Time, fewest int) ([]uuid.UUID, error) {
	defer s.lock()()
	p, box := s.data.sealedPolls[messageID], s.data.blind.boxes[messageID]
	p.ClosedAt, box.key.Private = &at, nil
	if len(box.ballots) < fewest {
		box.ballots = nil
	}
	s.data.sealedPolls[messageID], s.data.blind.boxes[messageID] = p, box
	voters := make([]uuid.UUID, len(box.tokens))
	for i, t := range box.tokens {
		voters[i] = t.UserID
	}
	return voters, nil
}

// BallotTokensAfter implements polls.BlindBox.
func (s *Store) BallotTokensAfter(_ context.Context, messageID, after uuid.UUID, limit int) ([]chat.BallotToken, int, error) {
	defer s.lock()()
	box := s.data.blind.boxes[messageID]
	return byVoterAfter(box.tokens, func(t chat.BallotToken) (uuid.UUID, uuid.UUID) { return t.MessageID, t.UserID }, messageID, after, limit), box.erased, nil
}

// AnonymousBallotsAfter implements polls.BlindBox.
func (s *Store) AnonymousBallotsAfter(_ context.Context, messageID uuid.UUID, after []byte, limit int) ([]chat.AnonymousBallot, error) {
	defer s.lock()()
	var out []chat.AnonymousBallot
	for _, b := range s.data.blind.boxes[messageID].ballots {
		if bytes.Compare(b.Key, after) > 0 && len(out) < limit {
			out = append(out, b)
		}
	}
	return out, nil
}

// eraseTokens deletes that the person took tokens, but on the polls held
// keeps; the caller holds the lock.
func (s *Store) eraseTokens(userID uuid.UUID, held chat.Held) {
	delete(s.data.blind.keys, userID)
	for id, box := range s.data.blind.boxes {
		if s.covers(s.data.messages[id], held) {
			continue
		}
		before := len(box.tokens)
		box.tokens = slices.DeleteFunc(box.tokens, func(t chat.BallotToken) bool { return t.UserID == userID })
		box.erased += before - len(box.tokens)
		s.data.blind.boxes[id] = box
	}
}

// heldBallots is what a hold keeps of the anonymous sealed poll once it
// closed, who took a token and the ballots; the caller holds the lock.
func (s *Store) heldBallots(messageID uuid.UUID) *records.AnonymousPoll {
	if s.data.sealedPolls[messageID].ClosedAt == nil {
		return nil
	}
	box := s.data.blind.boxes[messageID]
	out := &records.AnonymousPoll{}
	for _, t := range box.tokens {
		out.Voters = append(out.Voters, t.UserID)
	}
	for _, b := range box.ballots {
		out.Ballots = append(out.Ballots, base64.StdEncoding.EncodeToString(b.Ciphertext))
	}
	return out
}
