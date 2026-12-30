// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"errors"
	"iter"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// RetentionStore is what retention, a person's data export and the
// deletion of their account need of the store
// (docs/adr/0016-retention-and-personal-data.md).
type RetentionStore interface {
	// ExpiredRoots returns up to limit messages outside a thread
	// (a thread's first message or one without replies) written before
	// before, in channelID or, for the zero id, in every channel, whose
	// thread held covers in no message, by when they were written, behind
	// after (its CreatedAt and ID; the zero value for the first).
	ExpiredRoots(ctx context.Context, before time.Time, channelID uuid.UUID, held chat.Held, after ExpiredRoot, limit int) ([]ExpiredRoot, error)
	// DeleteThreads removes the messages roots names with their replies,
	// versions, reactions, mentions, pins, saves and thread follows, and
	// unlinks the quotes of them, which keep author and time; their
	// files are marked deleted at at, for the purge. It returns how many
	// messages it removed.
	DeleteThreads(ctx context.Context, roots []uuid.UUID, at time.Time) (int, error)
	// MessagesByAuthor lists an author's messages older than the cursor
	// id, newest first.
	MessagesByAuthor(ctx context.Context, authorID, before uuid.UUID, limit int) ([]chat.Message, error)
	// CommandsByUser lists the messages that show a command the person
	// typed (chat.Command), older than the cursor id, newest first.
	CommandsByUser(ctx context.Context, userID, before uuid.UUID, limit int) ([]chat.Message, error)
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
// its channel, which is told, and when it was written.
type ExpiredRoot struct {
	ID, ChannelID uuid.UUID
	CreatedAt     time.Time
}

// expireBatch is how many threads one transaction of ExpireMessages
// removes, so no statement holds many rows however much has expired.
const expireBatch = 200

// Expiry is what ExpireMessages removes: the threads whose first message
// was written before Before, in Channel or, for the zero id, in every
// channel. A thread goes by its first message, its replies with it,
// however new; one a legal hold covers in any message stays, and one
// something of a module lives by (chat.Attached) is the module's to remove
// (RemoveThread).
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
	for after := (ExpiredRoot{}); ; {
		n, roots, err := s.expireOnce(ctx, e, after)
		total += n
		if err != nil || len(roots) < expireBatch {
			return total, err
		}
		after = roots[len(roots)-1]
	}
}

// expireOnce deletes one batch of threads, chosen in its transaction
// under the holds' lock (Kernel.HeldNow), and tells each channel it
// touched, so open screens refetch (messages.expired, ids only). It
// returns how many messages went and the threads it looked at.
func (s *Service) expireOnce(ctx context.Context, e Expiry, after ExpiredRoot) (int, []ExpiredRoot, error) {
	var n int
	var chosen []ExpiredRoot
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		held, err := s.k.HeldNow(ctx, tx)
		if err != nil {
			return err
		}
		if chosen, err = tx.ExpiredRoots(ctx, e.Before, e.Channel, held, after, expireBatch); err != nil {
			return err
		}
		n, err = s.deleteUnattached(ctx, tx, chosen)
		return err
	})
	return n, chosen, err
}

// deleteUnattached is deleteThreads but for the threads of messages
// something of a module lives by.
func (s *Service) deleteUnattached(ctx context.Context, tx Store, roots []ExpiredRoot) (int, error) {
	if len(roots) == 0 {
		return 0, nil
	}
	attached, err := s.k.AttachedAmong(ctx, idsOfRoots(roots))
	if err != nil {
		return 0, err
	}
	free := slices.DeleteFunc(slices.Clone(roots), func(r ExpiredRoot) bool { return slices.Contains(attached, r.ID) })
	if len(free) == 0 {
		return 0, nil
	}
	return s.deleteThreads(ctx, tx, free)
}

func idsOfRoots(roots []ExpiredRoot) []uuid.UUID {
	ids := make([]uuid.UUID, len(roots))
	for i, r := range roots {
		ids[i] = r.ID
	}
	return ids
}

// RemoveThread deletes a message something of a module lived by, which is
// gone in the caller's transaction, with its thread, as retention does; false
// when a legal hold covers a message of the thread, and all of it stays. A
// message that is gone already is no error. It checks no caller; the
// module's own retention and a demo visitor's erasure call it.
func (s *Service) RemoveThread(ctx context.Context, root uuid.UUID) (bool, error) {
	free := false
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		m, ok, err := s.lockThread(ctx, tx, root)
		free = ok
		if err != nil || !ok || m.ID == (uuid.UUID{}) {
			return err
		}
		_, err = s.deleteThreads(ctx, tx, []ExpiredRoot{{ID: root, ChannelID: m.ChannelID}})
		return err
	})
	return free && err == nil, err
}

// LockThread keeps replies out of a thread until the caller's transaction
// ends and reports whether no legal hold covers a message of it: for a
// module that removes more than the thread and has to know first. It
// checks no caller.
func (s *Service) LockThread(ctx context.Context, root uuid.UUID) (bool, error) {
	free := false
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		var err error
		_, free, err = s.lockThread(ctx, tx, root)
		return err
	})
	return free && err == nil, err
}

// lockThread locks root and then asks the holds, so that a reply under way
// is seen and none joins later. A message that is gone is free, and zero.
func (s *Service) lockThread(ctx context.Context, tx Store, root uuid.UUID) (chat.Message, bool, error) {
	held, err := s.k.HeldNow(ctx, tx)
	if err != nil {
		return chat.Message{}, false, err
	}
	m, err := tx.MessageForUpdate(ctx, root)
	if errors.Is(err, chat.ErrNotFound) {
		return chat.Message{}, true, nil
	}
	if err != nil {
		return chat.Message{}, false, err
	}
	covered, err := tx.HeldThreads(ctx, []uuid.UUID{root}, held)
	return m, err == nil && len(covered) == 0, err
}

// deleteThreads deletes the threads of roots in tx and tells each channel
// it touched.
func (s *Service) deleteThreads(ctx context.Context, tx Store, roots []ExpiredRoot) (int, error) {
	channels := map[uuid.UUID]bool{}
	for _, r := range roots {
		channels[r.ChannelID] = true
	}
	n, err := tx.DeleteThreads(ctx, idsOfRoots(roots), s.k.Now())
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
// Typed marks a command they typed that a workflow's or an assistant's
// message shows: Text is the command, and of the message only where and
// when it is.
type AuthoredMessage struct {
	chat.Message
	Text      string
	Encrypted bool
	Embedding *chat.EmbeddingInfo
	Typed     bool
}

// MessagesBy returns every message a person wrote, newest first, then the
// commands they typed that others' messages show, each with its
// text from the body reader (Bodies), read a page at a time while the
// sequence is consumed, for their data export (GDPR Art. 15, 20). It
// checks no caller; the asking module does.
func (s *Service) MessagesBy(ctx context.Context, authorID uuid.UUID) iter.Seq2[AuthoredMessage, error] {
	return func(yield func(AuthoredMessage, error) bool) {
		for _, read := range []func(context.Context, uuid.UUID, uuid.UUID) ([]AuthoredMessage, uuid.UUID, error){s.authoredPage, s.typedPage} {
			for before := uuid.Max(); before != (uuid.UUID{}); {
				page, next, err := read(ctx, authorID, before)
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

// typedPage is authoredPage for the commands they typed that others'
// messages show.
func (s *Service) typedPage(ctx context.Context, userID, before uuid.UUID) ([]AuthoredMessage, uuid.UUID, error) {
	page, err := s.store.CommandsByUser(ctx, userID, before, exportPage)
	if err != nil || len(page) == 0 {
		return nil, uuid.UUID{}, err
	}
	out := make([]AuthoredMessage, len(page))
	for i, m := range page {
		out[i] = AuthoredMessage{ID: m.ID, ChannelID: m.ChannelID, ThreadRootID: m.ThreadRootID, CreatedAt: m.CreatedAt, Text: m.Command.Text, Typed: true}
	}
	if len(page) < exportPage {
		return out, uuid.UUID{}, nil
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
