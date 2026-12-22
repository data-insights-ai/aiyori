// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// changeLog is what changed (ADR 0032): each conversation's changes,
// oldest first, whose last Seq is its position, and its head; what each
// person was told on their own topic; and tx, the number of the
// transaction that writes, which stands for PostgreSQL's transaction id.
type changeLog struct {
	tx       uint64
	of       map[uuid.UUID][]loggedChange
	heads    map[uuid.UUID]fakeHead
	threads  map[uuid.UUID]fakeThread
	personal []fakePersonal
}

// loggedChange is a conversation's change and when it was written, which
// the pruning goes by.
type loggedChange struct {
	changes.Change
	at time.Time
}

// fakeThread is a thread's position and the transaction that set it.
type fakeThread struct {
	channelID uuid.UUID
	seq       int64
	tx        uint64
}

// fakeHead is a head's positions and the transaction that last moved it;
// seq is the conversation's position, which outlives its pruned changes.
type fakeHead struct {
	seq                              int64
	lastMsg, lastBroadcast, lastMeta int64
	tx                               uint64
	large                            bool
}

type fakePersonal struct {
	userID uuid.UUID
	tx     uint64
	at     time.Time
	change changes.Personal
}

func newChangeLog() changeLog {
	return changeLog{of: map[uuid.UUID][]loggedChange{}, heads: map[uuid.UUID]fakeHead{}, threads: map[uuid.UUID]fakeThread{}}
}

func (l changeLog) clone() changeLog {
	out := changeLog{tx: l.tx, of: maps.Clone(l.of), heads: maps.Clone(l.heads), threads: maps.Clone(l.threads), personal: slices.Clone(l.personal)}
	for id, c := range out.of {
		out.of[id] = slices.Clone(c)
	}
	return out
}

// Emit implements chat.Store.
func (s *Store) Emit(_ context.Context, events ...chat.Event) error {
	if !s.inTx {
		return errors.New("chattest: Emit outside InTx")
	}
	for _, e := range events {
		if e.Positioned() {
			e.Seq = s.position(e)
		}
		if userID, ok := e.Personal(); ok {
			s.data.log.personal = append(s.data.log.personal, fakePersonal{userID: userID, tx: s.data.log.tx, at: s.data.now(),
				change: changes.Personal{Kind: e.Type, ChannelID: e.ChannelID, MessageID: e.MessageID, ThreadRootID: e.ThreadRootID}})
		}
		s.data.events = append(s.data.events, e)
	}
	return nil
}

// Notify implements chat.Store.
func (s *Store) Notify(_ context.Context, messages ...notify.Message) error {
	if !s.inTx {
		return errors.New("chattest: Notify outside InTx")
	}
	s.data.notices = append(s.data.notices, messages...)
	return nil
}

// InsertSystemLines implements channels.Store.
func (s *Store) InsertSystemLines(ctx context.Context, lines []chat.Message) error {
	for _, m := range lines {
		if err := s.InsertMessage(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

// Notices returns what the committed transactions asked notify for and
// forgets it.
func (s *Store) Notices() []notify.Message {
	defer s.lock()()
	out := s.data.notices
	s.data.notices = nil
	return out
}

// Events returns the committed events and forgets them.
func (s *Store) Events() []chat.Event {
	defer s.lock()()
	out := s.data.events
	s.data.events = nil
	return out
}

// position takes the conversation's next position for e, keeps the
// change and moves the head, as the postgres store does; a posted message
// keeps its position too.
func (s *Store) position(e chat.Event) int64 {
	log := &s.data.log
	seq := s.seq(e.ChannelID) + 1
	log.of[e.ChannelID] = append(log.of[e.ChannelID], loggedChange{Seq: seq, Kind: e.Type, MessageID: e.MessageID, ThreadRootID: e.ThreadRootID, at: s.data.now()})
	head := log.heads[e.ChannelID]
	head.tx, head.seq = log.tx, seq
	if e.News {
		head.lastMsg = seq
	}
	if e.Broadcast {
		head.lastBroadcast = seq
	}
	if e.Meta {
		head.lastMeta = seq
	}
	// As the postgres store: a member more or fewer may make it large or
	// small again.
	if e.Type == chat.MemberAdded || e.Type == chat.MemberRemoved {
		switch n := s.countMembers(e.ChannelID); {
		case n >= chat.LargeFrom:
			head.large = true
		case n < chat.SmallBelow:
			head.large = false
		}
	}
	log.heads[e.ChannelID] = head
	if e.ThreadNews && e.ThreadRootID != (uuid.UUID{}) {
		log.threads[e.ThreadRootID] = fakeThread{channelID: e.ChannelID, seq: seq, tx: log.tx}
	}
	if m, ok := s.data.messages[e.MessageID]; ok && e.Type == chat.MessagePosted && m.Seq == 0 {
		m.Seq = seq
		s.data.messages[e.MessageID] = m
	}
	return seq
}

// seq is the conversation's position; the caller holds the lock.
func (s *Store) seq(channelID uuid.UUID) int64 {
	return s.data.log.heads[channelID].seq
}

// ChangesSince implements changes.Store.
func (s *Store) ChangesSince(_ context.Context, channelID uuid.UUID, since int64, limit int) (changes.Since, error) {
	defer s.lock()()
	var items []changes.Change
	for _, c := range s.data.log.of[channelID] {
		if c.Seq > since && len(items) < limit {
			items = append(items, c.Change)
		}
	}
	return changes.After(since, s.seq(channelID), items), nil
}

// fakeEpoch names the fake database in cursors.
var fakeEpoch = uuid.MustParse("0193a5d0-0000-7000-8000-00000000e90c")

// SyncPoint implements changes.Store: no transaction runs beside a read,
// so the oldest still running is the next one.
func (s *Store) SyncPoint(context.Context) (changes.Point, error) {
	defer s.lock()()
	return changes.Point{Epoch: fakeEpoch.String(), Xmin: s.data.log.tx + 1}, nil
}

// HeadsSince implements changes.Store. The position read to is that of
// the message at the member's read position, which the postgres store
// moves further when nothing from others follows it.
func (s *Store) HeadsSince(_ context.Context, userID uuid.UUID, xmin uint64, reach []uuid.UUID) ([]chat.Head, error) {
	defer s.lock()()
	var out []chat.Head
	for id, h := range s.data.log.heads {
		key := [2]uuid.UUID{id, userID}
		if _, member := s.data.members[key]; !member || h.tx < xmin || !reaches(reach, id) {
			continue
		}
		out = append(out, s.headOf(key))
	}
	slices.SortFunc(out, func(a, b chat.Head) int { return a.ChannelID.Compare(b.ChannelID) })
	return out, nil
}

// ThreadsSince implements changes.Store, as the PostgreSQL query does: the
// followed threads, in the person's conversations, positioned at or
// after xmin.
func (s *Store) ThreadsSince(_ context.Context, userID uuid.UUID, xmin uint64, reach []uuid.UUID) ([]chat.ThreadHead, error) {
	defer s.lock()()
	var out []chat.ThreadHead
	for key, read := range s.data.threadReads {
		t, ok := s.data.log.threads[key[0]]
		_, member := s.data.members[[2]uuid.UUID{t.channelID, userID}]
		if key[1] != userID || read.unfollowed || !ok || t.tx < xmin || !member || !reaches(reach, t.channelID) {
			continue
		}
		out = append(out, chat.ThreadHead{ChannelID: t.channelID, RootID: key[0], Seq: t.seq})
	}
	slices.SortFunc(out, func(a, b chat.ThreadHead) int { return a.RootID.Compare(b.RootID) })
	return out, nil
}

// PersonalSince implements changes.Store.
func (s *Store) PersonalSince(_ context.Context, userID uuid.UUID, xmin uint64, limit int) ([]changes.Personal, error) {
	defer s.lock()()
	var out []changes.Personal
	for _, p := range s.data.log.personal {
		if p.userID == userID && p.tx >= xmin && len(out) < limit {
			out = append(out, p.change)
		}
	}
	return out, nil
}

// PruneChanges implements changes.Store: the heads keep the positions.
func (s *Store) PruneChanges(_ context.Context, before time.Time) (int, error) {
	defer s.lock()()
	old := func(at time.Time) bool { return at.Before(before) }
	n := len(s.data.log.personal)
	s.data.log.personal = slices.DeleteFunc(s.data.log.personal, func(p fakePersonal) bool { return old(p.at) })
	n -= len(s.data.log.personal)
	for id, c := range s.data.log.of {
		kept := slices.DeleteFunc(c, func(l loggedChange) bool { return old(l.at) })
		n += len(c) - len(kept)
		s.data.log.of[id] = kept
	}
	return n, nil
}

// LockMember implements chat.Store; InTx already serializes.
func (s *Store) LockMember(context.Context, uuid.UUID, uuid.UUID) error { return nil }

// MemberIDsOfChannel implements changes.Store.
func (s *Store) MemberIDsOfChannel(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for key := range s.data.members {
		if key[0] == channelID {
			out = append(out, key[1])
		}
	}
	return out, nil
}

// HeadTopicsOf implements changes.Store, by id: the fake keeps no time of
// reading.
func (s *Store) HeadTopicsOf(_ context.Context, userID uuid.UUID, reach []uuid.UUID, most int) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for key := range s.data.members {
		if key[1] != userID {
			continue
		}
		if reach == nil && s.data.log.heads[key[0]].large || reach != nil && slices.Contains(reach, key[0]) {
			out = append(out, key[0])
		}
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return a.Compare(b) })
	return out[:min(len(out), most)], nil
}

// Large implements presence.Store.
func (s *Store) Large(_ context.Context, channelID uuid.UUID) (bool, error) {
	defer s.lock()()
	return s.data.log.heads[channelID].large, nil
}

// headOf is a member's head of a conversation, key being the conversation
// and the member: the read position is that of the message the member
// read to (HeadsSince).
func (s *Store) headOf(key [2]uuid.UUID) chat.Head {
	h := s.data.log.heads[key[0]]
	return chat.Head{ChannelID: key[0], Seq: s.seq(key[0]), LastMsgSeq: h.lastMsg, LastBroadcastSeq: h.lastBroadcast,
		LastMetaSeq: h.lastMeta, ReadSeq: s.data.messages[s.data.reads[key]].Seq}
}
