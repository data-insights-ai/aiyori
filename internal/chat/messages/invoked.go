// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/chat/notices"
)

// answer posts in as the answer of an agent that is no member of the
// channel into its open invocation's reply, when in.ID is that reply
// (ADR 0040); false for anyone else, whose post goes the members' way.
func (s *Service) answer(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, bool, error) {
	a, inv, ok, err := s.answering(ctx, channelID, in.ID)
	if err != nil || !ok {
		return chat.MessageView{}, false, err
	}
	m, err := s.postAnswer(ctx, a, inv, in)
	return m, true, err
}

// answering is the open invocation whose reply the message id is, when
// the caller is an agent that is no member of the channel.
func (s *Service) answering(ctx context.Context, channelID, id uuid.UUID) (chat.Access, chat.Invocation, bool, error) {
	if id == (uuid.UUID{}) {
		return chat.Access{}, chat.Invocation{}, false, nil
	}
	a, err := s.k.ReadAccess(ctx, channelID)
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return chat.Access{}, chat.Invocation{}, false, nil
	case err != nil:
		return chat.Access{}, chat.Invocation{}, false, err
	case a.Joined():
		return chat.Access{}, chat.Invocation{}, false, nil
	}
	i := slices.IndexFunc(a.Invocations, func(inv chat.Invocation) bool { return inv.ReplyID == id })
	if i < 0 {
		return chat.Access{}, chat.Invocation{}, false, nil
	}
	return a, a.Invocations[i], true, nil
}

// postAnswer posts the answer of an agent that is no member into its
// invocation's reply: text only, in the thread of the message that asked,
// while the invocation is still open; the answer closes it, and with it
// its read handle. It asks no other agent; it mentions the members it
// names, as every answer does (mentions.OfAnswer), but no group and not
// the channel.
func (s *Service) postAnswer(ctx context.Context, a chat.Access, inv chat.Invocation, in chat.NewMessage) (chat.MessageView, error) {
	root := cmp.Or(inv.ThreadRootID, inv.MessageID)
	text, err := answerText(in, root)
	if err != nil {
		return chat.MessageView{}, err
	}
	set, err := s.mentions.OfAnswer(ctx, a, text)
	if err != nil {
		return chat.MessageView{}, err
	}
	if err := chat.Writable(a.Channel); err != nil {
		return chat.MessageView{}, err
	}
	kind, party, err := s.k.Author(ctx, a.Caller.UserID)
	if err != nil {
		return chat.MessageView{}, err
	}
	m := chat.Message{ID: in.ID, ChannelID: a.Channel.ID, AuthorID: a.Caller.UserID, CreatedAt: s.k.Now(), ThreadRootID: root, ReadGrant: inv.Grant}
	if m.AgentDepth, err = s.k.AgentDepth(ctx, kind, m); err != nil {
		return chat.MessageView{}, err
	}
	err = s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		return s.insertAnswer(ctx, tx, events, a, m, text, set)
	})
	if err != nil {
		return s.postedMeanwhile(ctx, a.Channel.ID, m.ID, err)
	}
	return chat.MessageView{Message: m, AuthorKind: kind, AuthorParty: party, Markdown: text}, nil
}

// answerText is the text of an answer of an agent that is no member,
// which is text alone, in the thread of root.
func answerText(in chat.NewMessage, root uuid.UUID) (string, error) {
	if in.Sealed != nil || len(in.AttachmentIDs) > 0 || in.Structured() || in.AlsoInChannel ||
		in.ThreadRootID != (uuid.UUID{}) && in.ThreadRootID != root || root == (uuid.UUID{}) {
		return "", fmt.Errorf("%w: an agent that is no member answers with text into its reply only", chat.ErrInvalidInput)
	}
	text, err := postedText(in)
	if err == nil && text == "" {
		err = fmt.Errorf("%w: markdown: the answer's text", chat.ErrInvalidInput)
	}
	return text, err
}

// insertAnswer stores the answer m of a's caller with its text and the
// mentions of set, once its invocation is still open, tells those it
// mentions, and closes the invocation with it.
func (s *Service) insertAnswer(ctx context.Context, tx chat.Store, events *chat.Events, a chat.Access, m chat.Message, text string, set mentions.Set) error {
	if err := s.k.StillInvoked(ctx, a, m.ID); err != nil {
		return err
	}
	// The root's lock waits for its delete in flight, as a member's reply
	// does; an agent that is no member follows no thread.
	r, err := tx.MessageForUpdate(ctx, m.ThreadRootID)
	if err != nil && !errors.Is(err, chat.ErrNotFound) {
		return fmt.Errorf("thread root: %w", err)
	}
	if err := chat.RootOf(r, err, m.ChannelID); err != nil {
		return err
	}
	if err := tx.InsertMessage(ctx, m); err != nil {
		return err
	}
	if err := tx.InsertVersion(ctx, chat.Version{MessageID: m.ID, Number: 1, Markdown: text, CreatedAt: m.CreatedAt}); err != nil {
		return err
	}
	posted := chat.MessageEvent(chat.MessagePosted, m)
	// The author, whose answer a workflow's step may wait for.
	posted.UserID = m.AuthorID
	events.Add(posted)
	told, err := mentions.RecordAnswer(ctx, tx, events, m, set)
	if err != nil {
		return err
	}
	if err := notices.Mentioned(ctx, tx, m, told); err != nil {
		return err
	}
	return s.k.AnswerClosed(ctx, m.ID, chat.Answer{State: chat.AnswerDone})
}

// settled is a post that goes no member's way: one the caller posted
// already under in.ID or with the request's key (a retry), or an agent's answer into its
// invocation's reply.
func (s *Service) settled(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, bool, error) {
	if done, ok, err := s.once(ctx, channelID, in.Once); err != nil || ok {
		return done, ok, err
	}
	if done, ok, err := s.posted(ctx, channelID, in.ID); err != nil || ok {
		return done, ok, err
	}
	if in.ReplyID != (uuid.UUID{}) {
		reply := in
		reply.ID = in.ReplyID
		if done, ok, err := s.posted(ctx, channelID, reply.ID); err != nil || ok {
			return done, ok, err
		}
		return s.answer(ctx, channelID, reply)
	}
	return s.answer(ctx, channelID, in)
}

// attach attaches what the member's message m carries and closes the call
// it answers, when it names one (chat.NewMessage.ReplyID), in the message's
// transaction.
func (s *Service) attach(ctx context.Context, tx chat.Store, a chat.Access, m chat.Message, in chat.NewMessage) ([]chat.Attachment, error) {
	if in.ReplyID != (uuid.UUID{}) {
		by, err := s.k.AnsweredAs(ctx, m.AuthorID, m.ChannelID, in.ReplyID, m.ID)
		if err != nil {
			return nil, err
		}
		if by != m.ID {
			return nil, answeredError{by: by}
		}
	}
	return forms.AttachParts(ctx, tx, a, m, in)
}

// answeredError undoes a post that names a call the message by answered
// already: a retry, which gets that one (postedMeanwhile).
type answeredError struct{ by uuid.UUID }

func (answeredError) Error() string { return "chat: the call is answered" }

// Unwrap has a retry whose first message is gone read as one that names no
// open call.
func (answeredError) Unwrap() error { return chat.ErrNoCall }
