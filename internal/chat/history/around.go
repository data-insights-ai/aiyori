// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package history

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// MessagesAround returns the page of a channel's list centered on one
// message: it, half the rest of the limit older and half newer (more of
// one side where the other has fewer), newest first, so a link or a read
// position opens in one request. Next leads to older messages (as with
// [Service.Messages]), Prev to newer ones ([Service.MessagesAfter]); each
// is zero at its end. The message must be in the channel's list, not a
// reply that stays in its thread; ErrNotFound otherwise.
func (s *Service) MessagesAround(ctx context.Context, channelID, around uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	a, err := s.k.ReadAccess(ctx, channelID)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	m, err := s.store.MessageByID(ctx, around)
	if errors.Is(err, chat.ErrNotFound) || err == nil && (m.ChannelID != channelID || m.Reply() && !m.AlsoInChannel || !a.Reads(m)) {
		return chat.Page[chat.MessageView]{}, fmt.Errorf("%w: around: no message in this channel's list", chat.ErrNotFound)
	}
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	return s.aroundIn(ctx, a, s.channelList(a), m, limit)
}

// MessagesAfter lists the limit messages of a channel's list that follow
// the cursor id, newest first; after the zero id, the oldest. Prev leads
// on to newer ones and is zero at the newest; Next leads back to older
// ones, zero from the oldest.
func (s *Service) MessagesAfter(ctx context.Context, channelID, after uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	a, err := s.k.ReadAccess(ctx, channelID)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	return s.afterIn(ctx, a, s.channelList(a), after, limit)
}

// RepliesAround is [Service.MessagesAround] for a thread's replies: the
// page centered on one of them, so a permalink to an old reply opens in
// one request. Next leads to older replies ([Service.Replies]), Prev to
// newer ones ([Service.RepliesAfter]). A message that is no reply of the
// thread is ErrNotFound.
func (s *Service) RepliesAround(ctx context.Context, rootID, around uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	a, err := s.thread(ctx, rootID)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	m, err := s.store.MessageByID(ctx, around)
	if errors.Is(err, chat.ErrNotFound) || err == nil && (m.ThreadRootID != rootID || !a.Reads(m)) {
		return chat.Page[chat.MessageView]{}, fmt.Errorf("%w: around: no reply in this thread", chat.ErrNotFound)
	}
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	return s.aroundIn(ctx, a, s.threadList(a, rootID), m, limit)
}

// RepliesAfter is [Service.MessagesAfter] for a thread's replies.
func (s *Service) RepliesAfter(ctx context.Context, rootID, after uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	a, err := s.thread(ctx, rootID)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	return s.afterIn(ctx, a, s.threadList(a, rootID), after, limit)
}

// thread is the caller's access to a thread it may read, by its first
// message; a reply has no thread of its own.
func (s *Service) thread(ctx context.Context, rootID uuid.UUID) (chat.Access, error) {
	root, a, err := s.k.ReadMessage(ctx, rootID)
	if err != nil {
		return chat.Access{}, err
	}
	if root.Reply() {
		return chat.Access{}, fmt.Errorf("%w: messageId: a reply has no thread of its own", chat.ErrInvalidInput)
	}
	return a, nil
}

// list reads one list, a channel's or a thread's, away from a cursor:
// older messages newest first, newer ones oldest first, of those the
// caller reads (chat.Access.Bounds).
type list struct {
	older, newer func(ctx context.Context, cursor uuid.UUID, limit int) ([]chat.Message, error)
}

func (s *Service) channelList(a chat.Access) list {
	return list{
		older: func(ctx context.Context, c uuid.UUID, n int) ([]chat.Message, error) {
			return s.store.MessagesOfChannel(ctx, a.Channel.ID, c, n, a.Bounds())
		},
		newer: func(ctx context.Context, c uuid.UUID, n int) ([]chat.Message, error) {
			return s.store.MessagesOfChannelAfter(ctx, a.Channel.ID, c, n, a.Bounds())
		},
	}
}

func (s *Service) threadList(a chat.Access, rootID uuid.UUID) list {
	return list{
		older: func(ctx context.Context, c uuid.UUID, n int) ([]chat.Message, error) {
			return s.store.RepliesOf(ctx, rootID, c, n, a.Bounds())
		},
		newer: func(ctx context.Context, c uuid.UUID, n int) ([]chat.Message, error) {
			return s.store.RepliesOfAfter(ctx, rootID, c, n, a.Bounds())
		},
	}
}

func (s *Service) aroundIn(ctx context.Context, a chat.Access, l list, m chat.Message, limit int) (chat.Page[chat.MessageView], error) {
	n := paging.Limit(limit) - 1
	older, err := l.older(ctx, m.ID, n+1)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	newer, err := l.newer(ctx, m.ID, n+1)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	// Half each way; a side with fewer gives the rest to the other.
	newerN := min(len(newer), max(n/2, n-len(older)))
	olderN := min(len(older), n-newerN)
	return s.stretchPage(ctx, a, stretch{newer: newer, newerN: newerN, middle: &m, older: older, olderN: olderN})
}

func (s *Service) afterIn(ctx context.Context, a chat.Access, l list, after uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	limit = paging.Limit(limit)
	newer, err := l.newer(ctx, after, limit+1)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	page, err := s.stretchPage(ctx, a, stretch{newer: newer, newerN: limit})
	if err == nil && len(page.Items) > 0 && after != (uuid.UUID{}) {
		// The cursor's own message, at least, is older.
		page.Next = page.Items[len(page.Items)-1].ID
	}
	return page, err
}

// stretch is a part of a list: newer messages oldest first, the one in
// the middle, older ones newest first, each side read one beyond its
// share to tell whether more follow.
type stretch struct {
	newer          []chat.Message
	newerN, olderN int
	middle         *chat.Message
	older          []chat.Message
}

func (s *Service) stretchPage(ctx context.Context, a chat.Access, w stretch) (chat.Page[chat.MessageView], error) {
	more := len(w.newer) > w.newerN
	newer := w.newer[:min(len(w.newer), w.newerN)]
	older := w.older[:min(len(w.older), w.olderN)]
	items := slices.Clone(newer)
	slices.Reverse(items)
	if w.middle != nil {
		items = append(items, *w.middle)
	}
	items = append(items, older...)
	page, err := s.k.Page(ctx, a.Channel, items, len(items)+1)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	if len(page.Items) == 0 {
		return page, nil
	}
	if more {
		page.Prev = page.Items[0].ID
	}
	if len(w.older) > w.olderN {
		page.Next = page.Items[len(page.Items)-1].ID
	}
	return page, nil
}
