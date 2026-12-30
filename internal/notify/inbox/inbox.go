// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package inbox

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// inboxDepth bounds the unread notifications, and the unread threads, the
// inbox gathers.
const inboxDepth = 200

// openThreads bounds the threads OpenItems counts: the page the web app
// loads and counts too (inboxItems.ts, countedThreads).
const openThreads = 50

// Inbox is what needs a person now, newest first in each part.
type Inbox struct {
	Channels []notify.Conversation
	Direct   []notify.Conversation
	Mentions []notify.Notification
	Threads  []ThreadActivity
	// Notifications are the other unread notifications, of the producers'
	// sources: due reminders, news of assistants, action items, changes
	// of a membership.
	Notifications []notify.Notification
	// Reactions are the unread entries about the reactions to the
	// person's own messages, one per message; no badge counts them.
	Reactions []notify.Notification
}

// ThreadActivity is a thread the person follows with unread replies.
type ThreadActivity struct {
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	// Unread counts the replies not read.
	Unread      int
	LastReplyAt time.Time
}

// Inbox gathers the caller's unread conversations (muted ones left out),
// the threads they follow with unread replies, and their unread
// notifications, mentions apart. Direct messages and thread replies have no
// notification (Source.Kept): their conversations and threads stand for
// them. The web app's bell counts what this lists but the reactions.
func (s *Service) Inbox(ctx context.Context) (Inbox, error) {
	me, err := notify.Caller(ctx)
	if err != nil {
		return Inbox{}, err
	}
	unread, err := s.store.UnreadOf(ctx, me, false, inboxDepth)
	if err != nil {
		return Inbox{}, err
	}
	// The entries about reactions have a depth of their own, so many of
	// them crowd out no mention.
	reactions, err := s.store.UnreadOf(ctx, me, true, inboxDepth)
	if err != nil {
		return Inbox{}, err
	}
	if reactions, err = s.withReactions(ctx, me, reactions); err != nil {
		return Inbox{}, err
	}
	unread = append(unread, reactions...)
	threads, err := s.kernel.Conversations().UnreadThreads(ctx, inboxDepth)
	if err != nil {
		return Inbox{}, err
	}
	in := Inbox{Channels: []notify.Conversation{}, Direct: []notify.Conversation{}}
	in.sort(unread, threads)
	if err := s.conversationsOf(ctx, me, &in); err != nil {
		return Inbox{}, err
	}
	return in, nil
}

// OpenItems is the number on the installed app's icon: how many items ask
// for the caller, so neither the reactions, which it does not read, nor
// channels that are only unread, or it would hardly ever go. The web app
// counts the same while it is open (inboxItems.ts, needsPerson).
func (s *Service) OpenItems(ctx context.Context) (int, error) {
	me, err := notify.Caller(ctx)
	if err != nil {
		return 0, err
	}
	unread, err := s.store.UnreadOf(ctx, me, false, inboxDepth)
	if err != nil {
		return 0, err
	}
	threads, err := s.kernel.Conversations().UnreadThreads(ctx, openThreads)
	if err != nil {
		return 0, err
	}
	var in Inbox
	if err := s.conversationsOf(ctx, me, &in); err != nil {
		return 0, err
	}
	return len(in.Direct) + len(unread) + len(threads), nil
}

// sort files the followed threads and the unread notifications, newest
// first, under their part.
func (in *Inbox) sort(unread []notify.Notification, followed []notify.Thread) {
	in.Mentions, in.Notifications, in.Reactions = []notify.Notification{}, []notify.Notification{}, []notify.Notification{}
	in.Threads = make([]ThreadActivity, 0, len(followed))
	for _, t := range followed {
		in.Threads = append(in.Threads, ThreadActivity{ChannelID: t.ChannelID, ThreadRootID: t.RootID, Unread: t.Unread, LastReplyAt: t.LastReplyAt})
	}
	for _, n := range unread {
		switch n.Source {
		case notify.SourceMention, notify.SourceKeyword:
			in.Mentions = append(in.Mentions, n)
		case notify.SourceReaction:
			in.Reactions = append(in.Reactions, n)
		default:
			in.Notifications = append(in.Notifications, n)
		}
	}
}

// conversationsOf adds the caller's unread conversations, newest first,
// without muted ones.
func (s *Service) conversationsOf(ctx context.Context, me uuid.UUID, in *Inbox) error {
	conversations, err := s.kernel.Conversations().Unread(ctx)
	if err != nil {
		return err
	}
	overrides, err := s.kernel.Store().ChannelSettingsOfUser(ctx, me)
	if err != nil {
		return err
	}
	muted := map[uuid.UUID]bool{}
	for _, c := range overrides {
		muted[c.ChannelID] = c.Muted
	}
	slices.SortFunc(conversations, func(a, b notify.Conversation) int {
		return b.LastMessageAt.Compare(a.LastMessageAt)
	})
	for _, c := range conversations {
		switch {
		case muted[c.ChannelID]:
		case c.Direct:
			in.Direct = append(in.Direct, c)
		default:
			in.Channels = append(in.Channels, c)
		}
	}
	return nil
}
