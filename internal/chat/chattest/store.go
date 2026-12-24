// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package chattest has in-memory fakes of the chat module's ports, for the
// tests of the service and of its HTTP adapter.
package chattest

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

type data struct {
	// fileQueries counts FilesOfChannel, for a test of what a page costs.
	fileQueries int
	channels    map[uuid.UUID]chat.Channel
	members     map[[2]uuid.UUID]chat.Member
	messages    map[uuid.UUID]chat.Message
	versions    map[uuid.UUID][]chat.Version
	reads       map[[2]uuid.UUID]uuid.UUID // a member's read position
	readAt      map[[2]uuid.UUID]time.Time // when they last marked it
	files       map[uuid.UUID]chat.Attachment
	// scanDue is when a pending scan is due, or its lease.
	scanDue    map[uuid.UUID]time.Time
	mentions   map[[2]uuid.UUID]uuid.UUID   // message and person to channel
	broadcasts map[uuid.UUID]chat.Broadcast // per message
	// reactions and acks are kept oldest first; threadReads map a follower
	// to their read position in a thread and whether they unfollowed it.
	reactions   []chat.Reaction
	acks        []chat.Acknowledgement
	threadReads map[[2]uuid.UUID]threadRead
	statuses    map[uuid.UUID]presence.Status
	pins        map[uuid.UUID]organizing.Pin
	saved       map[[2]uuid.UUID]organizing.Saved // by person and message
	sidebars    map[uuid.UUID]sidebar.Sidebar
	events      []chat.Event
	// log is what changed, by conversation and by person (ADR 0032).
	log      changeLog
	notices  []notify.Message
	jobs     []chat.AnswerJob
	observed []chat.ObserveJob
	// embeddings are the vectors by message; one counts while its version
	// is the current text, as the triggers keep it in the postgres store.
	embeddings map[uuid.UUID]embedding
	// textless are the messages without text a reset queued, until dropped:
	// only a text queues a message otherwise.
	textless map[uuid.UUID]bool
	expired  map[[2]uuid.UUID]bool // relayed copies retention deleted, by channel and origin
	stops    []answers.StopJob
	// interactions by message; answers oldest first.
	interactions map[uuid.UUID]chat.Interaction
	answers      []chat.InteractionAnswer
	polls        map[uuid.UUID]chat.Poll
	anonymous    map[uuid.UUID]anonymousPoll              // an anonymous poll's ballots, by message
	sealedPolls  map[uuid.UUID]chat.SealedPoll            // by message
	ballots      []chat.SealedBallot                      // sealed polls' ballots, one per voter
	links        map[[2]uuid.UUID]grouplinks.Link         // linked groups, by channel and group
	through      map[[3]uuid.UUID]bool                    // a member's groups, by channel, person and group
	removals     map[[2]uuid.UUID]time.Time               // last taken out by hand, by channel and person
	failDelete   func(channelID, userID uuid.UUID) error  // FailDeleteMember
	onLock       func(tx chat.Store, channelID uuid.UUID) // OnLock
	listed       int                                      // MemberListings
	held         map[uuid.UUID]heldMessage                // deleted messages legal holds keep
	kept         kept                                     // what holds keep apart
	posters      map[uuid.UUID][]poster                   // by channel, in the order named
	labels       labelData
	// now stamps the changes the pruning goes by (SetClock).
	now func() time.Time
}

func (d data) clone() data {
	versions := make(map[uuid.UUID][]chat.Version, len(d.versions))
	for id, v := range d.versions {
		versions[id] = slices.Clone(v)
	}
	return data{
		channels: maps.Clone(d.channels), members: maps.Clone(d.members), messages: maps.Clone(d.messages), versions: versions,
		reads: maps.Clone(d.reads), readAt: maps.Clone(d.readAt), files: maps.Clone(d.files), scanDue: maps.Clone(d.scanDue),
		mentions: maps.Clone(d.mentions), broadcasts: maps.Clone(d.broadcasts),
		reactions: slices.Clone(d.reactions), threadReads: maps.Clone(d.threadReads), acks: slices.Clone(d.acks),
		statuses: maps.Clone(d.statuses), pins: maps.Clone(d.pins), saved: maps.Clone(d.saved), sidebars: maps.Clone(d.sidebars),
		events: slices.Clone(d.events), log: d.log.clone(), notices: slices.Clone(d.notices), jobs: slices.Clone(d.jobs),
		observed: slices.Clone(d.observed), stops: slices.Clone(d.stops), expired: maps.Clone(d.expired),
		embeddings:   maps.Clone(d.embeddings),
		textless:     maps.Clone(d.textless),
		interactions: maps.Clone(d.interactions), answers: slices.Clone(d.answers), polls: maps.Clone(d.polls),
		anonymous: cloneAnonymous(d.anonymous), held: maps.Clone(d.held),
		links: maps.Clone(d.links), through: maps.Clone(d.through), removals: maps.Clone(d.removals), failDelete: d.failDelete, onLock: d.onLock, listed: d.listed,
		posters: maps.Clone(d.posters), now: d.now, labels: d.labels.clone(),
		sealedPolls: maps.Clone(d.sealedPolls), ballots: slices.Clone(d.ballots),
		kept: kept{
			reactions: slices.Clone(d.kept.reactions), acks: slices.Clone(d.kept.acks), answers: slices.Clone(d.kept.answers),
			ballots: slices.Clone(d.kept.ballots),
		},
	}
}

// Store is an in-memory chat.Store. InTx works on a copy and keeps it only
// when fn succeeds, like a transaction; events count only when it commits.
type Store struct {
	mu   *sync.Mutex
	data *data
	inTx bool
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{mu: &sync.Mutex{}, data: &data{
		channels: map[uuid.UUID]chat.Channel{}, members: map[[2]uuid.UUID]chat.Member{},
		messages: map[uuid.UUID]chat.Message{}, versions: map[uuid.UUID][]chat.Version{}, reads: map[[2]uuid.UUID]uuid.UUID{}, readAt: map[[2]uuid.UUID]time.Time{},
		files: map[uuid.UUID]chat.Attachment{}, scanDue: map[uuid.UUID]time.Time{},
		mentions: map[[2]uuid.UUID]uuid.UUID{}, broadcasts: map[uuid.UUID]chat.Broadcast{},
		threadReads: map[[2]uuid.UUID]threadRead{},
		log:         newChangeLog(),
		statuses:    map[uuid.UUID]presence.Status{}, pins: map[uuid.UUID]organizing.Pin{}, saved: map[[2]uuid.UUID]organizing.Saved{},
		sidebars: map[uuid.UUID]sidebar.Sidebar{}, expired: map[[2]uuid.UUID]bool{}, embeddings: map[uuid.UUID]embedding{}, textless: map[uuid.UUID]bool{},
		interactions: map[uuid.UUID]chat.Interaction{}, polls: map[uuid.UUID]chat.Poll{}, anonymous: map[uuid.UUID]anonymousPoll{}, held: map[uuid.UUID]heldMessage{},
		links: map[[2]uuid.UUID]grouplinks.Link{}, through: map[[3]uuid.UUID]bool{}, removals: map[[2]uuid.UUID]time.Time{},
		posters: map[uuid.UUID][]poster{}, now: time.Now, labels: newLabelData(), sealedPolls: map[uuid.UUID]chat.SealedPoll{},
	}}
}

// SetClock makes the store stamp its changes with now's time, as
// PostgreSQL stamps them with its own: a stack sets its clock.
func (s *Store) SetClock(now func() time.Time) {
	defer s.lock()()
	s.data.now = now
}

// lock is a no-op inside InTx, which holds the lock for the whole call.
func (s *Store) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

// InTx implements chat.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, chat.Store) error) error {
	defer s.lock()()
	copied := s.data.clone()
	copied.log.tx++
	if err := fn(ctx, &Store{data: &copied, inTx: true}); err != nil {
		return err
	}
	*s.data = copied
	return nil
}

// InsertChannel implements chat.Store.
func (s *Store) InsertChannel(_ context.Context, c chat.Channel) error {
	defer s.lock()()
	for _, other := range s.data.channels {
		if c.Name != "" && other.Name == c.Name || c.DirectKey != "" && other.DirectKey == c.DirectKey {
			return fmt.Errorf("%w: name: taken by another channel", chat.ErrConflict)
		}
	}
	s.data.channels[c.ID] = c
	return nil
}

// ChannelByID implements chat.Store.
func (s *Store) ChannelByID(_ context.Context, id uuid.UUID) (chat.Channel, error) {
	defer s.lock()()
	c, ok := s.data.channels[id]
	if !ok {
		return chat.Channel{}, chat.ErrNotFound
	}
	return c, nil
}

// ChannelForUpdate implements chat.Store; InTx already serializes. The
// hook of OnLock runs first, in the transaction.
func (s *Store) ChannelForUpdate(ctx context.Context, id uuid.UUID) (chat.Channel, error) {
	return s.lockChannel(ctx, id)
}

// ChannelForKeyShare implements chat.Store as ChannelForUpdate.
func (s *Store) ChannelForKeyShare(ctx context.Context, id uuid.UUID) (chat.Channel, error) {
	return s.lockChannel(ctx, id)
}

func (s *Store) lockChannel(ctx context.Context, id uuid.UUID) (chat.Channel, error) {
	if s.data.onLock != nil {
		s.data.onLock(s, id)
	}
	return s.ChannelByID(ctx, id)
}

// ChannelByDirectKey implements chat.Store.
func (s *Store) ChannelByDirectKey(_ context.Context, key string) (chat.Channel, error) {
	defer s.lock()()
	for _, c := range s.data.channels {
		if c.DirectKey == key {
			return c, nil
		}
	}
	return chat.Channel{}, chat.ErrNotFound
}

// UpdateChannel implements chat.Store.
func (s *Store) UpdateChannel(_ context.Context, c chat.Channel) error {
	defer s.lock()()
	if _, ok := s.data.channels[c.ID]; !ok {
		return chat.ErrNotFound
	}
	for id, other := range s.data.channels {
		if id != c.ID && c.Name != "" && other.Name == c.Name {
			return fmt.Errorf("%w: name: taken by another channel", chat.ErrConflict)
		}
	}
	s.data.channels[c.ID] = c
	return nil
}

// InsertMember implements chat.Store.
func (s *Store) InsertMember(ctx context.Context, m chat.Member) error {
	_, err := s.InsertNewMember(ctx, m)
	return err
}

// InsertNewMember implements chat.Store; an existing member stays as is,
// a new one has read up to the newest message the channel shows.
func (s *Store) InsertNewMember(_ context.Context, m chat.Member) (bool, error) {
	defer s.lock()()
	key := [2]uuid.UUID{m.ChannelID, m.UserID}
	if _, ok := s.data.members[key]; ok {
		return false, nil
	}
	s.data.members[key] = m
	for _, msg := range s.data.messages {
		if msg.ChannelID == m.ChannelID && (!msg.Reply() || msg.AlsoInChannel) && msg.ID.Compare(s.data.reads[key]) > 0 {
			s.data.reads[key] = msg.ID
		}
	}
	return true, nil
}

// Member implements chat.Store.
func (s *Store) Member(_ context.Context, channelID, userID uuid.UUID) (chat.Member, error) {
	defer s.lock()()
	m, ok := s.data.members[[2]uuid.UUID{channelID, userID}]
	if !ok {
		return chat.Member{}, chat.ErrNotFound
	}
	key := [2]uuid.UUID{channelID, userID}
	m.LastReadID, m.Looked = s.data.reads[key], !s.data.readAt[key].IsZero()
	return m, nil
}

// CountMembers implements chat.Store.
func (s *Store) CountMembers(_ context.Context, channelID uuid.UUID) (int, error) {
	defer s.lock()()
	n := 0
	for key := range s.data.members {
		if key[0] == channelID {
			n++
		}
	}
	return n, nil
}

// CountMembersUpTo implements chat.Store.
func (s *Store) CountMembersUpTo(_ context.Context, channelID uuid.UUID, most int) (int, error) {
	defer s.lock()()
	return min(s.countMembers(channelID), most), nil
}

// MembersAmong implements chat.Store.
func (s *Store) MembersAmong(_ context.Context, channelID uuid.UUID, userIDs []uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, id := range userIDs {
		if _, ok := s.data.members[[2]uuid.UUID{channelID, id}]; ok && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// OwnersOfChannel implements chat.Store.
func (s *Store) OwnersOfChannel(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var owners []chat.Member
	for key, m := range s.data.members {
		if key[0] == channelID && m.Role == chat.RoleOwner {
			owners = append(owners, m)
		}
	}
	slices.SortFunc(owners, func(a, b chat.Member) int {
		return cmp.Or(a.JoinedAt.Compare(b.JoinedAt), a.UserID.Compare(b.UserID))
	})
	out := make([]uuid.UUID, len(owners))
	for i, m := range owners {
		out[i] = m.UserID
	}
	return out, nil
}

// MemberListings is how often MembersOfChannel read a channel's whole
// member list: a test of a path that must not grow with the channel
// compares it before and after.
func (s *Store) MemberListings() int {
	defer s.lock()()
	return s.data.listed
}

// MembersOfChannel implements chat.Store.
func (s *Store) MembersOfChannel(_ context.Context, channelID uuid.UUID) ([]chat.Member, error) {
	defer s.lock()()
	s.data.listed++
	var out []chat.Member
	for key, m := range s.data.members {
		if key[0] == channelID {
			m.LastReadID, m.Looked = s.data.reads[key], !s.data.readAt[key].IsZero()
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b chat.Member) int {
		return cmp.Or(a.JoinedAt.Compare(b.JoinedAt), a.UserID.Compare(b.UserID))
	})
	return out, nil
}

// ReadStates implements chat.Store, as its PostgreSQL queries do.
func (s *Store) ReadStates(_ context.Context, channelID, threadRootID, messageID uuid.UUID, userIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	defer s.lock()()
	m, ok := s.data.messages[messageID]
	out := map[uuid.UUID]bool{}
	for _, id := range userIDs {
		if threadRootID != (uuid.UUID{}) {
			if t, follows := s.data.threadReads[[2]uuid.UUID{threadRootID, id}]; follows && ok {
				out[id] = !news(m, t.read, t.at)
			}
			continue
		}
		key := [2]uuid.UUID{channelID, id}
		if _, member := s.data.members[key]; member && ok {
			out[id] = !news(m, s.data.reads[key], s.data.readAt[key])
		}
	}
	return out, nil
}

// news reports whether m is news to a reader at read who last marked it
// at at: it is past the position, or an answer that closed since.
func news(m chat.Message, read uuid.UUID, at time.Time) bool {
	return m.ID.Compare(read) > 0 || !at.IsZero() && m.Answer.ClosedAt.After(at)
}

// DeleteMembers implements channels.Store.
func (s *Store) DeleteMembers(_ context.Context, channelID uuid.UUID, userIDs []uuid.UUID) error {
	defer s.lock()()
	for _, userID := range userIDs {
		key := [2]uuid.UUID{channelID, userID}
		if _, ok := s.data.members[key]; !ok {
			return chat.ErrNotFound
		}
		if err := s.deleteFails(channelID, userID); err != nil {
			return err
		}
		delete(s.data.members, key)
		delete(s.data.reads, key)
		s.forgetThrough(channelID, userID) // the rows go with the membership
	}
	return nil
}

// SetRole changes a member's role (tests only; the API has no operation yet).
func (s *Store) SetRole(channelID, userID uuid.UUID, role chat.Role) {
	defer s.lock()()
	key := [2]uuid.UUID{channelID, userID}
	m := s.data.members[key]
	m.Role = role
	s.data.members[key] = m
}

// SetEncrypted marks a channel end-to-end encrypted, for tests without
// the delivery service, which creating one needs.
func (s *Store) SetEncrypted(id uuid.UUID) {
	defer s.lock()()
	c := s.data.channels[id]
	c.Encrypted = true
	s.data.channels[id] = c
}
