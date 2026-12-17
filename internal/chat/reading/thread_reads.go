// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/paging"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// FollowedThread is a thread someone follows: its first message, its
// newest reply (which orders the list, deleted or not), when its newest
// reply that is not deleted was written (zero when none is), and the
// replies from others they have not read, up to [chat.MaxUnread], and its
// position (chat.ThreadHead).
type FollowedThread struct {
	Root        chat.Message
	LastReplyID uuid.UUID
	LastReplyAt time.Time
	Unread      int
	Seq         int64
}

// FollowedThreadView is a followed thread with its first message's text,
// files and reactions.
type FollowedThreadView struct {
	Root        chat.MessageView
	LastReplyID uuid.UUID
	Unread      int
	Seq         int64
}

// MarkThreadRead records that the caller has read the thread of rootID up
// to and including the reply replyID. The position moves forward only;
// reading a thread does not make the caller follow it. Their
// notifications of the thread up to that reply are marked read, and
// their other sessions hear thread.read.
func (s *Service) MarkThreadRead(ctx context.Context, rootID, replyID uuid.UUID) error {
	root, a, err := s.k.Message(ctx, rootID)
	if err != nil {
		return err
	}
	reply, err := s.store.MessageByID(ctx, replyID)
	if err != nil && !errors.Is(err, chat.ErrNotFound) {
		return fmt.Errorf("thread read position: %w", err)
	}
	if err != nil || reply.ThreadRootID != root.ID {
		return fmt.Errorf("%w: messageId: not a reply in this thread", chat.ErrInvalidInput)
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		marked, err := markRead(ctx, tx, a.Caller.UserID, root, replyID, s.k.Now())
		if marked {
			events.Add(chat.Event{Type: chat.ThreadRead, Topic: chat.UserTopic(a.Caller.UserID), ChannelID: root.ChannelID, ThreadRootID: root.ID})
		}
		return err
	})
}

// MyThreads lists the threads the caller follows in conversations they may
// read, newest reply first, older than before (the zero UUID for the
// newest); with unreadOnly only those with replies they have not read.
func (s *Service) MyThreads(ctx context.Context, before uuid.UUID, limit int, unreadOnly bool) (chat.Page[FollowedThreadView], error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.Page[FollowedThreadView]{}, err
	}
	if before == (uuid.UUID{}) {
		before = uuid.Max()
	}
	limit = paging.Limit(limit)
	threads, err := s.store.ThreadsOfUser(ctx, threadsOf(p, unreadOnly, before, limit+1))
	if err != nil {
		return chat.Page[FollowedThreadView]{}, err
	}
	page := chat.PageOf(threads, limit, func(t FollowedThread) uuid.UUID { return t.LastReplyID })
	out, err := s.views(ctx, page.Items)
	if err != nil {
		return chat.Page[FollowedThreadView]{}, err
	}
	return chat.Page[FollowedThreadView]{Items: out, Next: page.Next}, nil
}

// MaxByRoot is how many threads ThreadsByRoot names at once.
const MaxByRoot = 100

// ThreadsByRoot lists those of the threads with these first messages that
// the caller follows, as MyThreads shows them, unread or not, newest reply
// first: what a client refetches when a thread's position moved (ADR
// 0032) instead of its whole list. At most MaxByRoot.
func (s *Service) ThreadsByRoot(ctx context.Context, roots []uuid.UUID) ([]FollowedThreadView, error) {
	if len(roots) > MaxByRoot {
		return nil, fmt.Errorf("%w: root: at most %d", chat.ErrInvalidInput, MaxByRoot)
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	q := threadsOf(p, false, uuid.Max(), len(roots))
	q.Roots = roots
	threads, err := s.store.ThreadsOfUser(ctx, q)
	if err != nil {
		return nil, err
	}
	return s.views(ctx, threads)
}

// views are threads with their first messages' text, files and reactions.
func (s *Service) views(ctx context.Context, threads []FollowedThread) ([]FollowedThreadView, error) {
	roots, err := s.rootViews(ctx, threads)
	if err != nil {
		return nil, err
	}
	out := make([]FollowedThreadView, len(threads))
	for i, t := range threads {
		out[i] = FollowedThreadView{Root: roots[t.Root.ID], LastReplyID: t.LastReplyID, Unread: t.Unread, Seq: t.Seq}
	}
	return out, nil
}

// UnreadThreads lists up to limit of the threads the caller follows with
// replies they have not read, in the conversations they may read, newest
// reply first, without the text, files and reactions of their first
// messages, which MyThreads loads: for counting and sorting them (the
// inbox).
func (s *Service) UnreadThreads(ctx context.Context, limit int) ([]FollowedThread, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	return s.store.ThreadsOfUser(ctx, threadsOf(p, true, uuid.Max(), limit))
}

// MarkAllThreadsRead marks every thread the caller follows, in the
// conversations they may read (a key's channels only), read up to its
// newest reply, with their notifications of those threads; their other
// sessions hear thread.read once. One transaction, a page of threads
// at a time.
func (s *Service) MarkAllThreadsRead(ctx context.Context) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		changed := false
		for before := uuid.Max(); ; {
			threads, err := tx.ThreadsOfUser(ctx, threadsOf(p, true, before, markPage))
			if err != nil {
				return err
			}
			for _, t := range threads {
				marked, err := markRead(ctx, tx, p.UserID, t.Root, t.LastReplyID, s.k.Now())
				if err != nil {
					return err
				}
				changed = changed || marked
			}
			if len(threads) < markPage {
				break
			}
			before = threads[len(threads)-1].LastReplyID
		}
		// One event for all: a person may follow thousands of threads, and
		// each event would refetch their thread list once.
		if changed {
			events.Add(chat.Event{Type: chat.ThreadRead, Topic: chat.UserTopic(p.UserID)})
		}
		return nil
	})
}

// markPage is how many threads MarkAllThreadsRead reads at a time.
const markPage = 100

// markRead moves the person's position in the thread of root forward to
// upTo, or marks it again at at, and says whether it did. Their
// notifications of the thread are read too, also for one who does not
// follow it (a keyword match in a reply).
func markRead(ctx context.Context, tx Store, userID uuid.UUID, root chat.Message, upTo uuid.UUID, at time.Time) (bool, error) {
	marked, err := tx.MarkThreadRead(ctx, root.ID, userID, upTo, at)
	if err != nil {
		return false, err
	}
	return marked, tx.Notify(ctx, notify.Seen{UserID: userID, ChannelID: root.ChannelID, ThreadRootID: root.ID, UpTo: upTo, At: at})
}

// threadsOf is the query of the principal's followed threads, in the
// conversations they may read.
func threadsOf(p identity.Principal, unreadOnly bool, before uuid.UUID, limit int) ThreadsQuery {
	return ThreadsQuery{UserID: p.UserID, Reach: p.Channels, PublicReads: p.ReadsPublic(), UnreadOnly: unreadOnly, Before: before, Limit: limit}
}

// rootViews loads the first messages of threads as views, one channel at a
// time, since text and files are read per channel.
func (s *Service) rootViews(ctx context.Context, threads []FollowedThread) (map[uuid.UUID]chat.MessageView, error) {
	byChannel := map[uuid.UUID][]chat.Message{}
	for _, t := range threads {
		byChannel[t.Root.ChannelID] = append(byChannel[t.Root.ChannelID], t.Root)
	}
	out := make(map[uuid.UUID]chat.MessageView, len(threads))
	for channelID, roots := range byChannel {
		c, err := s.store.ChannelByID(ctx, channelID)
		if err != nil {
			return nil, err
		}
		views, err := s.k.Page(ctx, c, roots, len(roots))
		if err != nil {
			return nil, err
		}
		for _, v := range views.Items {
			out[v.ID] = v
		}
	}
	return out, nil
}
