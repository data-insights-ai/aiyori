// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Whether a post may go out, and posting once: what Post checks first,
// and what the scheduler (internal/modules/schedule) asks of chat so a scheduled
// message is checked before it is kept and posted once.

// posted finds the caller's message with a preset id, so a retried post
// does not post twice. The caller's own message is found before access:
// a message already posted stays posted, even when the caller has since
// lost access. An id another message has is refused only once the caller
// reads the channel, so a channel they may not read answers ErrNotFound
// whatever the id.
func (s *Service) posted(ctx context.Context, channelID, id uuid.UUID) (chat.MessageView, bool, error) {
	if id == (uuid.UUID{}) {
		return chat.MessageView{}, false, nil
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.MessageView{}, false, err
	}
	m, err := s.store.MessageByID(ctx, id)
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return chat.MessageView{}, false, nil
	case err != nil:
		return chat.MessageView{}, false, err
	case m.AuthorID != p.UserID || m.ChannelID != channelID:
		if _, err := s.k.AccessTo(ctx, channelID); err != nil {
			return chat.MessageView{}, false, err
		}
		return chat.MessageView{}, false, chat.ErrIDTaken
	}
	view, err := s.asPosted(ctx, m)
	return view, err == nil, err
}

// once is the message the request's key posted already, if any.
func (s *Service) once(ctx context.Context, channelID uuid.UUID, key chat.Once) (chat.MessageView, bool, error) {
	if key == nil || key.Posted() == (uuid.UUID{}) {
		return chat.MessageView{}, false, nil
	}
	view, ok, err := s.posted(ctx, channelID, key.Posted())
	if err == nil && !ok {
		err = chat.ErrNotFound // removed since; posting it again would be a second one
	}
	return view, ok, err
}

// asPosted is the caller's own message m whole, as its first post answered.
// A caller who no longer reads its channel gets the message alone: its
// thread, reactions and votes are what others did there since.
func (s *Service) asPosted(ctx context.Context, m chat.Message) (chat.MessageView, error) {
	a, err := s.k.AccessTo(ctx, m.ChannelID)
	switch {
	case errors.Is(err, chat.ErrNotFound), errors.Is(err, chat.ErrForbidden):
		return chat.MessageView{Message: m}, nil
	case err != nil:
		return chat.MessageView{}, err
	}
	page, err := s.k.Page(ctx, a.Channel, []chat.Message{m}, 1)
	if err != nil {
		return chat.MessageView{}, err
	}
	return page.Items[0], nil
}

// PostedBy reports whether the message id is posted, by userID in
// channelID; ErrIDTaken when another message has the id. It checks no
// caller: the scheduler asks it before it rebuilds a retry's author, so a
// message posted before its author lost access stays posted.
func (s *Service) PostedBy(ctx context.Context, userID, channelID, id uuid.UUID) (bool, error) {
	m, err := s.store.MessageByID(ctx, id)
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	case m.AuthorID != userID || m.ChannelID != channelID:
		return false, chat.ErrIDTaken
	}
	return true, nil
}

// Posted is when a message became news, its priority as posted and its
// author: news when it was posted, or for an assistant's answer, posted
// empty when it opened, when it closed; ErrNotFound when it is gone. It
// checks no caller: web push asks it to drop a push that waited too long
// and to title one with its priority and sender, and an answer that took
// longer than that still pushes when it closes.
func (s *Service) Posted(ctx context.Context, id uuid.UUID) (chat.News, error) {
	m, err := s.store.MessageByID(ctx, id)
	return chat.News{At: cmp.Or(m.Answer.ClosedAt, m.CreatedAt), Priority: notify.Priority(m.Priority.Level), AuthorID: m.AuthorID}, err
}

// Unread tells whether a member has not read the message yet, in its
// conversation, or for a reply in the thread of threadRootID, by the rule
// of Store.ReadStates. False for one who is no member; true for a reply
// in a thread they have no position in. It checks no caller: web push
// asks it before it pushes a message that waited to the person's other
// devices.
func (s *Service) Unread(ctx context.Context, userID, channelID, threadRootID, messageID uuid.UUID) (bool, error) {
	read, err := s.store.ReadStates(ctx, channelID, threadRootID, messageID, []uuid.UUID{userID})
	done, ok := read[userID]
	return err == nil && !done && (ok || threadRootID != (uuid.UUID{})), err
}

// postedMeanwhile handles a failed insert of a preset id: when an
// overlapping post of the same message (a retry whose first attempt was
// still running) committed first, the primary key refused this one, and
// the message is posted. So is one that names a call answered before
// (answeredError). Any other failure stays the error.
func (s *Service) postedMeanwhile(ctx context.Context, channelID, id uuid.UUID, failed error) (chat.MessageView, error) {
	answered, again := errors.AsType[answeredError](failed)
	if again {
		id = answered.by
	}
	if id == (uuid.UUID{}) || !again && !errors.Is(failed, chat.ErrConflict) {
		return chat.MessageView{}, failed
	}
	done, ok, err := s.posted(ctx, channelID, id)
	switch {
	case err != nil:
		return chat.MessageView{}, err
	case !ok:
		return chat.MessageView{}, failed
	}
	return done, nil
}

// CanPost reports whether the caller may post in the channel now: in
// the thread of its ThreadRootID unless that is the zero UUID, also in
// the channel when AlsoInChannel says so, and, unless its Markdown is
// empty, that text: nil when Post would accept it there, else Post's
// error (ErrNotifyAllRefused for an @channel or @here the caller
// may not send). Other modules check with it before they keep text to post
// later (drafts, without their text; scheduled messages, with it).
func (s *Service) CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	if !a.Joined() {
		return chat.ErrForbidden
	}
	if err := s.k.Postable(ctx, a, chat.ActOf(in.ThreadRootID, in.AlsoInChannel)); err != nil {
		return err
	}
	if in.Markdown != "" {
		if _, err := s.mentions.Mentioned(ctx, a, in.Markdown, ""); err != nil {
			return err
		}
	}
	if in.ThreadRootID == (uuid.UUID{}) {
		return nil
	}
	root, err := s.store.MessageByID(ctx, in.ThreadRootID)
	if err != nil && !errors.Is(err, chat.ErrNotFound) {
		return fmt.Errorf("thread root: %w", err)
	}
	return chat.RootOf(root, err, channelID)
}

// EditGuard runs on the locked message in an edit's transaction and may
// refuse the edit with its error.
type EditGuard func(ctx context.Context, tx chat.Store, locked chat.Message) error

// lockForEdit locks a message for its edit: not a deleted one nor a
// system message, and only as guard (when set) allows.
func lockForEdit(ctx context.Context, tx chat.Store, messageID uuid.UUID, guard EditGuard) (chat.Message, error) {
	locked, err := tx.MessageForUpdate(ctx, messageID)
	if err != nil {
		return chat.Message{}, err
	}
	if locked.Deleted() {
		return chat.Message{}, chat.ErrForbidden
	}
	if locked.System != nil {
		return chat.Message{}, chat.ErrSystemMessage
	}
	if guard != nil {
		if err := guard(ctx, tx, locked); err != nil {
			return chat.Message{}, err
		}
	}
	return locked, nil
}

// lockOwnForEdit is lockForEdit for an edit by its author of a, once they
// are still a member (chat.StillMember: a removal may commit after the
// checks before the transaction).
func lockOwnForEdit(ctx context.Context, tx chat.Store, a chat.Access, messageID uuid.UUID, guard EditGuard) (chat.Message, error) {
	if err := chat.StillMember(ctx, tx, a); err != nil {
		return chat.Message{}, err
	}
	return lockForEdit(ctx, tx, messageID, guard)
}

// CanRead reports whether the caller may read the channel now: nil, or
// ErrNotFound. Other modules ask it before the caller acts in a channel
// through someone else (a person sending what their service account
// proposed).
func (s *Service) CanRead(ctx context.Context, channelID uuid.UUID) error {
	_, err := s.k.AccessTo(ctx, channelID)
	return err
}
