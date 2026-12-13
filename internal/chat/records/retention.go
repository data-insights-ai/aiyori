// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"errors"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// RetentionStore is what retention, a person's data export and the
// deletion of their account need of the store
// (docs/adr/0016-retention-and-personal-data.md).
type RetentionStore interface {
	// ExpiredRoots returns up to limit messages outside a thread
	// (a thread's first message or one without replies) written before
	// before, in channelID or, for the zero id, in every channel, whose
	// thread held covers in no message.
	ExpiredRoots(ctx context.Context, before time.Time, channelID uuid.UUID, held chat.Held, limit int) ([]ExpiredRoot, error)
	// DeleteThreads removes the messages roots names with their replies,
	// versions, reactions, mentions, pins, saves and thread follows, and
	// unlinks the quotes of them, which keep author and time; their
	// files are marked deleted at at, for the purge. It returns how many
	// messages it removed.
	DeleteThreads(ctx context.Context, roots []uuid.UUID, at time.Time) (int, error)
	// MessagesByAuthor lists an author's messages older than the cursor
	// id, newest first.
	MessagesByAuthor(ctx context.Context, authorID, before uuid.UUID, limit int) ([]chat.Message, error)
	// ReactionsByUser lists a person's reactions, oldest first.
	ReactionsByUser(ctx context.Context, userID uuid.UUID) ([]chat.Reaction, error)
	// OwnedChannels lists the channels, not direct ones, the account owns.
	OwnedChannels(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	// MakeOwner makes the account an owner of the channel, adding it as a
	// member first when it is none.
	MakeOwner(ctx context.Context, channelID, userID uuid.UUID, at time.Time) error
	// PersonalData reads what PersonalData holds of a person.
	PersonalData(ctx context.Context, userID uuid.UUID) (PersonalData, error)
	// ErasePersonal deletes a person's status, saved messages, thread
	// follows and answers to buttons and forms, but answers on a message
	// held covers.
	ErasePersonal(ctx context.Context, userID uuid.UUID, held chat.Held) error
	// ForgetPoster drops p from every poster list and returns the channels
	// whose list named it.
	ForgetPoster(ctx context.Context, p chat.Poster) ([]uuid.UUID, error)
}

// ExpiredRoot is a thread's first message that retention removes, with
// its channel, which is told.
type ExpiredRoot struct {
	ID, ChannelID uuid.UUID
}

// expireBatch is how many threads one transaction of ExpireMessages
// removes, so no statement holds many rows however much has expired.
const expireBatch = 200

// Expiry is what ExpireMessages removes: the threads whose first message
// was written before Before, in Channel or, for the zero id, in every
// channel. A thread goes by its first message, its replies with it,
// however new; one a legal hold covers in any message stays.
type Expiry struct {
	Before  time.Time
	Channel uuid.UUID
}

// ExpireMessages deletes the messages a retention policy no longer keeps,
// with everything that hangs on them, a batch at a time, and returns how
// many. Their files leave the blob store with the next purge. Each
// channel that lost messages is told (messages.expired), so open screens
// refetch. It checks no caller; the api runs it on its own.
func (s *Service) ExpireMessages(ctx context.Context, e Expiry) (int, error) {
	total := 0
	for {
		n, roots, err := s.expireOnce(ctx, e)
		total += n
		if err != nil || roots < expireBatch {
			return total, err
		}
	}
}

// expireOnce deletes one batch of threads, chosen in its transaction
// under the holds' lock (Kernel.HeldNow), and tells each channel it
// touched, so open screens refetch (messages.expired, ids only). It
// returns how many messages went and how many threads it chose.
func (s *Service) expireOnce(ctx context.Context, e Expiry) (int, int, error) {
	var n, chosen int
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		held, err := s.k.HeldNow(ctx, tx)
		if err != nil {
			return err
		}
		roots, err := tx.ExpiredRoots(ctx, e.Before, e.Channel, held, expireBatch)
		if err != nil || len(roots) == 0 {
			return err
		}
		chosen = len(roots)
		n, err = s.deleteThreads(ctx, tx, roots)
		return err
	})
	return n, chosen, err
}

// deleteThreads deletes the threads of roots in tx and tells each channel
// it touched.
func (s *Service) deleteThreads(ctx context.Context, tx Store, roots []ExpiredRoot) (int, error) {
	ids := make([]uuid.UUID, len(roots))
	channels := map[uuid.UUID]bool{}
	for i, r := range roots {
		ids[i] = r.ID
		channels[r.ChannelID] = true
	}
	n, err := tx.DeleteThreads(ctx, ids, s.k.Now())
	if err != nil {
		return 0, err
	}
	for _, id := range slices.SortedFunc(maps.Keys(channels), uuid.UUID.Compare) {
		if err := tx.Emit(ctx, chat.ChannelEvent(chat.MessagesExpired, id)); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// exportPage is how many messages MessagesBy reads at once.
const exportPage = 500

// AuthoredMessage is a message a person wrote, with its current text;
// Text is empty for a deleted message and Encrypted marks one of an end-
// to-end encrypted channel, whose text the server does not have.
// Embedding says that the workspace search keeps a vector of its text.
type AuthoredMessage struct {
	chat.Message
	Text      string
	Encrypted bool
	Embedding *chat.EmbeddingInfo
}

// MessagesBy returns every message a person wrote, newest first, with its
// text from the body reader (Bodies), read a page at a time while the
// sequence is consumed, for their data export (GDPR Art. 15, 20). It
// checks no caller; the asking module does.
func (s *Service) MessagesBy(ctx context.Context, authorID uuid.UUID) iter.Seq2[AuthoredMessage, error] {
	return func(yield func(AuthoredMessage, error) bool) {
		for before := uuid.Max(); before != (uuid.UUID{}); {
			page, next, err := s.authoredPage(ctx, authorID, before)
			if err != nil {
				yield(AuthoredMessage{}, err)
				return
			}
			for _, m := range page {
				if !yield(m, nil) {
					return
				}
			}
			before = next
		}
	}
}

// authoredPage is one page of MessagesBy and where the next starts; the
// zero id when there is none.
func (s *Service) authoredPage(ctx context.Context, authorID, before uuid.UUID) ([]AuthoredMessage, uuid.UUID, error) {
	page, err := s.store.MessagesByAuthor(ctx, authorID, before, exportPage)
	if err != nil || len(page) == 0 {
		return nil, uuid.UUID{}, err
	}
	out, err := s.withText(ctx, page)
	if err != nil || len(page) < exportPage {
		return out, uuid.UUID{}, err
	}
	return out, page[len(page)-1].ID, nil
}

// withText reads the texts of messages through Bodies, one call per
// channel, and which of them have a vector; an encrypted channel's
// messages stay without text.
func (s *Service) withText(ctx context.Context, page []chat.Message) ([]AuthoredMessage, error) {
	byChannel := map[uuid.UUID][]uuid.UUID{}
	for _, m := range page {
		if !m.Deleted() {
			byChannel[m.ChannelID] = append(byChannel[m.ChannelID], m.ID)
		}
	}
	texts := map[uuid.UUID]string{}
	encrypted := map[uuid.UUID]bool{}
	for _, channelID := range slices.SortedFunc(maps.Keys(byChannel), uuid.UUID.Compare) {
		got, err := s.bodies.Bodies(ctx, channelID, byChannel[channelID])
		if errors.Is(err, chat.ErrEncrypted) {
			encrypted[channelID] = true
			continue
		}
		if err != nil {
			return nil, err
		}
		maps.Copy(texts, got)
	}
	ids := make([]uuid.UUID, len(page))
	for i, m := range page {
		ids[i] = m.ID
	}
	vectors, err := s.store.EmbeddingsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]AuthoredMessage, len(page))
	for i, m := range page {
		out[i] = AuthoredMessage{Message: m, Text: texts[m.ID], Encrypted: encrypted[m.ChannelID]}
		if v, ok := vectors[m.ID]; ok {
			out[i].Embedding = &v
		}
	}
	return out, nil
}

// ReactionsBy returns a person's reactions, for their data export. It
// checks no caller.
func (s *Service) ReactionsBy(ctx context.Context, userID uuid.UUID) ([]chat.Reaction, error) {
	return s.store.ReactionsByUser(ctx, userID)
}

// EraseMember removes what chat keeps of a deleted account for the
// account itself: its status, saved messages, thread follows and answers
// to buttons and forms, and its place on poster lists. Its
// messages and reactions stay, by an account that no longer resolves.
// The channels it alone owned pass on, so someone manages them
// (docs/adr/0016-retention-and-personal-data.md): a public one to the
// admins, a private or end-to-end encrypted one to its longest-standing
// remaining member, since being admin opens no private conversation; with
// nobody left to take it, the channel is archived. Each hand-over leaves
// a system message and an audit entry. It checks no caller; the asking
// module does.
func (s *Service) EraseMember(ctx context.Context, userID uuid.UUID, admins []uuid.UUID) error {
	var handed []handOver
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		channels, err := tx.OwnedChannels(ctx, userID)
		if err != nil {
			return err
		}
		for _, channelID := range channels {
			h, changed, err := s.handOver(ctx, tx, events, channelID, userID, admins)
			if err != nil {
				return err
			}
			if changed {
				handed = append(handed, h)
			}
		}
		held, err := s.k.HeldNow(ctx, tx)
		if err != nil {
			return err
		}
		if err := tx.ErasePersonal(ctx, userID, held); err != nil {
			return err
		}
		// Its announcement channels' lists change: their readers refetch.
		posting, err := tx.ForgetPoster(ctx, chat.Poster{Kind: chat.PosterAccount, ID: userID})
		if err != nil {
			return err
		}
		for _, channelID := range posting {
			events.Add(chat.ChannelEvent(chat.ChannelUpdated, channelID))
		}
		events.Add(chat.StatusEvent(userID))
		return nil
	})
	if err != nil {
		return err
	}
	p, _ := identity.PrincipalFrom(ctx)
	for _, h := range handed {
		s.k.Record(ctx, p, audit.ChannelUpdated, chat.ChannelTarget(h.channelID), h.details(userID))
	}
	return nil
}

// handOver is what became of a channel an erased account alone owned:
// its new owners, or archived when it had nobody to take it.
type handOver struct {
	channelID uuid.UUID
	owners    []uuid.UUID
	archived  bool
}

// details are the audit entry's: the erased account, and the new owners
// or the archive.
func (h handOver) details(erased uuid.UUID) map[string]string {
	d := map[string]string{"reason": "owner_erased", "erased": erased.String()}
	if h.archived {
		d["fields"], d["archived"] = "archived", "true"
		return d
	}
	owners := make([]string, len(h.owners))
	for i, id := range h.owners {
		owners[i] = id.String()
	}
	d["fields"], d["owners"] = "owners", strings.Join(owners, ",")
	return d
}

// handOver passes a channel the erased account owns on, in its lock,
// when the account owns it alone: a public one to the admins, a private
// or encrypted one to its successor, and archives it when there is no
// one. Whether it owns it alone is read in the lock, which a co-owner
// leaving takes too, so the channel is never left without an owner.
// changed is false when nothing changed: another owner stays, or the
// channel was archived already and nobody takes it. The system messages
// name the erased account as their author: its leaving made the change.
func (s *Service) handOver(ctx context.Context, tx Store, events *chat.Events, channelID, erased uuid.UUID, admins []uuid.UUID) (handOver, bool, error) {
	h := handOver{channelID: channelID}
	c, err := tx.ChannelForUpdate(ctx, channelID)
	if err != nil {
		return h, false, err
	}
	members, err := tx.MembersOfChannel(ctx, channelID)
	if err != nil || slices.ContainsFunc(members, func(m chat.Member) bool { return m.Role == chat.RoleOwner && m.UserID != erased }) {
		return h, false, err
	}
	now := s.k.Now()
	h.owners = admins
	if c.Kind != chat.KindPublic || c.Encrypted {
		if h.owners, err = s.successor(ctx, members, erased); err != nil {
			return h, false, err
		}
	}
	if len(h.owners) == 0 {
		if c.Archived() {
			return h, false, nil
		}
		h.archived, c.ArchivedAt = true, &now
		if err := tx.UpdateChannel(ctx, c); err != nil {
			return h, false, err
		}
		events.Add(chat.ChannelEvent(chat.ChannelUpdated, channelID))
		return h, true, chat.PostSystem(ctx, tx, channelID, erased, now, chat.System{Kind: chat.SystemArchived})
	}
	for _, owner := range h.owners {
		if err := tx.MakeOwner(ctx, channelID, owner, now); err != nil {
			return h, false, err
		}
		if err := chat.PostSystem(ctx, tx, channelID, erased, now, chat.System{Kind: chat.SystemAdded, UserID: owner, Owner: true}); err != nil {
			return h, false, err
		}
		events.Add(chat.ChannelEvent(chat.MemberAdded, channelID))
		events.ToMembers([]chat.Member{{ChannelID: channelID, UserID: owner}})
	}
	return h, true, nil
}

// successor is the member who takes over a private or encrypted channel
// from the erased account: the one who joined it first among the enabled
// people who are no guests among its members; none when nobody is left.
func (s *Service) successor(ctx context.Context, members []chat.Member, erased uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	for _, m := range members { // by joined_at, then id
		if m.UserID != erased {
			ids = append(ids, m.UserID)
		}
	}
	accounts := s.k.Accounts()
	active, err := accounts.ActiveOf(ctx, ids)
	if err != nil || len(active) == 0 {
		return nil, err
	}
	kinds, err := accounts.Kinds(ctx, active)
	if err != nil {
		return nil, err
	}
	guests, err := accounts.Guests(ctx, active)
	if err != nil {
		return nil, err
	}
	for _, id := range active { // ActiveOf keeps the order
		if kinds[id] == identity.KindPerson && !slices.Contains(guests, id) {
			return []uuid.UUID{id}, nil
		}
	}
	return nil, nil
}
