// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/chat/notices"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Post adds a message to a channel the caller is a member of, or a reply
// to a thread's first message there, with the caller's uploads to that
// channel. Its text may be empty when it attaches a file; such a message
// has no version. With in.ID set, a message of the caller that already has
// that id is returned instead of posting again.
func (s *Service) Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	if in.Sealed != nil {
		return s.postSealed(ctx, channelID, in)
	}
	var err error
	if in.Cards, err = rich.CheckCards(in.Cards); err != nil {
		return chat.MessageView{}, err
	}
	// A poll's form is derived before the post, which stores both; a
	// sealed poll is refused without ciphertext.
	if err := polls.Prepare(ctx, s.k, &in); err != nil {
		return chat.MessageView{}, err
	}
	if err := polls.PrepareSealed(ctx, s.k, &in); err != nil {
		return chat.MessageView{}, err
	}
	return s.post(ctx, channelID, in, chat.Quote{})
}

// post is Post, for a message that may quote another (Service.Quote).
func (s *Service) post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage, quote chat.Quote) (chat.MessageView, error) {
	if done, ok, err := s.settled(ctx, channelID, in); err != nil || ok {
		return done, err
	}
	a, text, err := s.postable(ctx, channelID, in)
	if err != nil {
		return chat.MessageView{}, err
	}
	if a, err = s.k.WithFileLimit(ctx, a); err != nil {
		return chat.MessageView{}, err
	}
	set, err := s.mentions.Mentioned(ctx, a, text, "")
	if err != nil {
		return chat.MessageView{}, err
	}
	kind, party, err := s.k.Author(ctx, a.Caller.UserID)
	if err != nil {
		return chat.MessageView{}, err
	}
	asked, err := s.toAnswer(ctx, a, kind, set.Named, text)
	if err != nil {
		return chat.MessageView{}, err
	}
	asked.Run = in.Run
	asked = asked.ByStep(in.Asks)
	m, err := s.newMessage(ctx, a, kind, in, quote)
	if err != nil {
		return chat.MessageView{}, err
	}
	var attached []chat.Attachment
	var replies []chat.Message
	var notAsked []chat.NotAsked
	err = s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		if err := insertPosted(ctx, tx, events, s.k.Now, a, &m, in); err != nil {
			return err
		}
		if attached, err = forms.AttachParts(ctx, tx, a, m, in); err != nil {
			return err
		}
		mentioned, err := firstVersion(ctx, tx, events, m, text, set)
		if err != nil {
			return err
		}
		if err := notices.Posted(ctx, tx, a.Channel, m, mentioned); err != nil {
			return err
		}
		if replies, notAsked, err = answers.Open(ctx, s.k, tx, events, a, m, asked, m.CreatedAt); err != nil {
			return err
		}
		return answers.Observe(ctx, tx, a.Channel, m, kind, text, asked)
	})
	if err != nil {
		return s.postedMeanwhile(ctx, channelID, in.ID, err)
	}
	return chat.MessageView{
		Message: m, AuthorKind: kind, AuthorParty: party, Markdown: text, Attachments: attached,
		NotAsked: append(asked.NotAsked, notAsked...), Answers: idsOf(replies),
		// The author of a first message follows its thread from its first reply on.
		Following:   !m.Reply(),
		Interaction: polls.Posted(m, in, forms.Posted(m, in.Interaction)),
	}, nil
}

// toAnswer is who a message of text asks to answer; one of files only
// asks none, as an assistant reads text.
func (s *Service) toAnswer(ctx context.Context, a chat.Access, kind identity.Kind, named []uuid.UUID, text string) (answers.Asked, error) {
	if text == "" {
		return answers.Asked{}, nil
	}
	return s.asker.ToAnswer(ctx, a, kind, named)
}

// insertPosted stores a new message under its thread's root, if any,
// with its event, once its author of a is still a member
// (chat.StillMember: a removal may commit after the checks before the
// transaction), and names it to the request's key. A message without a
// preset id gets its id and time here, after the waits for the channel,
// the member and the thread: readers page and mark as read by id, so one
// made before a wait would stand below what others posted meanwhile.
func insertPosted(
	ctx context.Context, tx chat.Store, events *chat.Events, now func() time.Time, a chat.Access, m *chat.Message, in chat.NewMessage,
) error {
	if err := chat.StillMember(ctx, tx, a); err != nil {
		return err
	}
	// The author's read position follows their message (ReadOwnMessage);
	// their row is taken before the conversation's head.
	if err := tx.LockMember(ctx, m.ChannelID, m.AuthorID); err != nil {
		return err
	}
	var root chat.Message
	if m.Reply() {
		var err error
		if root, err = threadRoot(ctx, tx, *m); err != nil {
			return err
		}
	}
	if in.ID == (uuid.UUID{}) {
		m.ID, m.CreatedAt = uuid.NewV7(), now()
	}
	if m.Reply() {
		if err := reading.Follow(ctx, tx, root, *m); err != nil {
			return err
		}
	}
	if err := tx.InsertMessage(ctx, *m); err != nil {
		return err
	}
	if in.Once != nil {
		if err := in.Once.Note(ctx, m.ID); err != nil {
			return err
		}
	}
	posted := chat.MessageEvent(chat.MessagePosted, *m)
	// The author, so readers stop showing them as typing.
	posted.UserID = m.AuthorID
	events.Add(posted)
	return nil
}

// Edit replaces a message's text and attaches more of the caller's
// uploads; only its author may, and the earlier text stays in the
// history. A nil markdown keeps the text and needs files to attach; a
// new text is 1 to 40000 characters, as in the API. A quote keeps its
// quoted words (keepsQuote, in newVersion).
func (s *Service) Edit(ctx context.Context, messageID uuid.UUID, markdown *string, attachmentIDs ...uuid.UUID) (chat.MessageView, error) {
	return s.EditGuarded(ctx, messageID, markdown, nil, attachmentIDs...)
}

// EditGuarded is Edit with guard, which runs on the locked message in the
// edit's transaction and may refuse it (EditRelayed).
func (s *Service) EditGuarded(ctx context.Context, messageID uuid.UUID, markdown *string, guard EditGuard, fileIDs ...uuid.UUID) (chat.MessageView, error) {
	text, err := editedText(markdown, len(fileIDs))
	if err != nil {
		return chat.MessageView{}, err
	}
	m, a, err := s.k.Editable(ctx, messageID)
	if err != nil {
		return chat.MessageView{}, err
	}
	// An edit says anew: the right to post now.
	if err := s.k.MayAct(ctx, a, chat.ActOf(m.ThreadRootID, m.AlsoInChannel)); err != nil {
		return chat.MessageView{}, err
	}
	had, err := s.mentions.BroadcastHad(ctx, messageID)
	if err != nil {
		return chat.MessageView{}, err
	}
	set, err := s.mentions.Mentioned(ctx, a, text, had)
	if err != nil {
		return chat.MessageView{}, err
	}
	if guard, err = s.previewsGuard(ctx, a, m, guard); err != nil {
		return chat.MessageView{}, err
	}
	now := s.k.Now()
	err = s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		locked, err := lockOwnForEdit(ctx, tx, a, messageID, guard)
		if err != nil {
			return err
		}
		events.Add(chat.MessageEvent(chat.MessageEdited, locked))
		if _, err = files.Attach(ctx, tx, a, messageID, fileIDs); err != nil {
			return err
		}
		if text != "" {
			if err := retext(ctx, tx, events, locked, set); err != nil {
				return err
			}
		}
		if err := s.newVersion(ctx, tx, locked, text, now); err != nil {
			return err
		}
		return tx.MarkEdited(ctx, messageID, now)
	})
	if err != nil {
		return chat.MessageView{}, err
	}
	return s.k.View(ctx, messageID)
}

// firstVersion stores the text of a new message and who it mentions, and
// returns them; a message of files only has neither.
func firstVersion(ctx context.Context, tx chat.Store, events *chat.Events, m chat.Message, text string, set mentions.Set) ([]uuid.UUID, error) {
	if text == "" {
		return nil, nil
	}
	mentioned, err := mentions.Record(ctx, tx, events, m, set)
	if err != nil {
		return nil, err
	}
	return mentioned, tx.InsertVersion(ctx, chat.Version{MessageID: m.ID, Number: 1, Markdown: text, CreatedAt: m.CreatedAt})
}

// retext checks a new text of m, which a poll with votes refuses (its
// question stays as they answered it), and records its mentions.
func retext(ctx context.Context, tx chat.Store, events *chat.Events, m chat.Message, set mentions.Set) error {
	if err := polls.Unvoted(ctx, tx, m.ID); err != nil {
		return err
	}
	return remention(ctx, tx, events, m, set)
}

// remention records an edited text's mentions and asks notify to tell
// those it mentions newly.
func remention(ctx context.Context, tx chat.Store, events *chat.Events, m chat.Message, set mentions.Set) error {
	added, err := mentions.Record(ctx, tx, events, m, set)
	if err != nil {
		return err
	}
	return notices.Mentioned(ctx, tx, m, added)
}

// postedText is the text of a new message, "" for files only.
func postedText(in chat.NewMessage) (string, error) {
	if (len(in.AttachmentIDs) > 0 || in.Interaction != nil || len(in.Cards) > 0) && strings.TrimSpace(in.Markdown) == "" {
		return "", nil
	}
	return chat.NormalizeMarkdown(in.Markdown)
}

// editedText is the new text of an edit, "" to keep the current one.
func editedText(markdown *string, files int) (string, error) {
	if markdown != nil {
		return chat.NormalizeMarkdown(*markdown)
	}
	if files == 0 {
		return "", fmt.Errorf("%w: markdown or attachmentIds: an edit changes at least one", chat.ErrInvalidInput)
	}
	return "", nil
}

// newVersion stores text as the next version of m; an empty text keeps
// the current one. A quote keeps its
// quoted words (keepsQuote).
func (s *Service) newVersion(ctx context.Context, tx chat.Store, m chat.Message, text string, at time.Time) error {
	messageID := m.ID
	versions, err := tx.VersionsOfMessage(ctx, messageID)
	if err != nil {
		return err
	}
	if err := keepsQuote(m, versions, text); err != nil || text == "" {
		return err
	}
	return tx.InsertVersion(ctx, chat.Version{MessageID: messageID, Number: len(versions) + 1, Markdown: text, CreatedAt: at})
}

// postable checks that the caller may post in to the channel and returns
// their access and the message's text.
func (s *Service) postable(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.Access, string, error) {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return chat.Access{}, "", err
	}
	if !a.Joined() {
		return chat.Access{}, "", chat.ErrForbidden
	}
	if err := s.k.Postable(ctx, a, chat.ActOf(in.ThreadRootID, in.AlsoInChannel)); err != nil {
		return chat.Access{}, "", err
	}
	text, err := postedText(in)
	if err != nil {
		return chat.Access{}, "", err
	}
	if in.AlsoInChannel && in.ThreadRootID == (uuid.UUID{}) {
		return chat.Access{}, "", fmt.Errorf("%w: alsoInChannel: only for a reply", chat.ErrInvalidInput)
	}
	if in.AgentDepth < 0 || in.AgentDepth > chat.MaxAgentDepth {
		return chat.Access{}, "", fmt.Errorf("%w: agentHops: 0 to %d", chat.ErrInvalidInput, chat.MaxAgentDepth)
	}
	if err := in.Priority.Check(in.ThreadRootID != (uuid.UUID{})); err != nil {
		return chat.Access{}, "", err
	}
	return a, text, nil
}

// threadRoot checks that a reply's thread starts with a message of the
// same channel that is no reply itself and not deleted, and returns it,
// locked.
func threadRoot(ctx context.Context, tx chat.Store, reply chat.Message) (chat.Message, error) {
	// The lock waits for a delete of the root in flight, so a reply never
	// lands on a root deleted at the same moment.
	root, err := tx.MessageForUpdate(ctx, reply.ThreadRootID)
	if err != nil && !errors.Is(err, chat.ErrNotFound) {
		return chat.Message{}, fmt.Errorf("thread root: %w", err)
	}
	return root, chat.RootOf(root, err, reply.ChannelID)
}

// idsOf is the ids of messages, in order: the answers a post opened.
func idsOf(messages []chat.Message) []uuid.UUID {
	out := make([]uuid.UUID, len(messages))
	for i, m := range messages {
		out[i] = m.ID
	}
	return out
}
