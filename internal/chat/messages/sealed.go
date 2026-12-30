// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/notices"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
)

// Messages of an end-to-end encrypted channel
// (docs/adr/0006-end-to-end-encryption.md): the server stores the MLS
// ciphertext as the version's text and reads nothing in it, so a sealed
// message mentions nobody, asks no assistant, has no link previews,
// buttons or cards, and its notifications say "New message" (Bodies
// refuses the channel). The delivery service admits it only in the
// group's current epoch (chat.Epochs).

// postSealed is Post for a sealed message.
func (s *Service) postSealed(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	if done, ok, err := s.once(ctx, channelID, in.Once); err != nil || ok {
		return done, err
	}
	if done, ok, err := s.posted(ctx, channelID, in.ID); err != nil || ok {
		return done, err
	}
	if err := s.timely(in.ID); err != nil {
		return chat.MessageView{}, err
	}
	a, ciphertext, err := s.sealable(ctx, channelID, in)
	if err != nil {
		return chat.MessageView{}, err
	}
	kind, party, err := s.k.Author(ctx, a.Caller.UserID)
	if err != nil {
		return chat.MessageView{}, err
	}
	m := chat.Message{
		ID: cmp.Or(in.ID, uuid.NewV7()), ChannelID: channelID, AuthorID: a.Caller.UserID, CreatedAt: s.k.Now(),
		ThreadRootID: in.ThreadRootID, AlsoInChannel: in.AlsoInChannel, Priority: in.Priority,
	}
	var attached []chat.Attachment
	err = s.k.Admits(ctx, channelID, in.Sealed.Epoch, func(ctx context.Context, _ int32) error {
		return s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
			if err := insertPosted(ctx, tx, events, s.k.Now, a, &m, in); err != nil {
				return err
			}
			if attached, err = files.Attach(ctx, tx, a, m.ID, in.AttachmentIDs); err != nil {
				return err
			}
			if err := sealedParts(ctx, tx, m, in, ciphertext); err != nil {
				return err
			}
			return notices.Posted(ctx, tx, a.Channel, m, nil)
		})
	})
	if errors.Is(err, chat.ErrStaleEpoch) || errors.Is(err, chat.ErrEncryptionUnavailable) {
		return chat.MessageView{}, err
	}
	if err != nil {
		return s.postedMeanwhile(ctx, channelID, in.ID, err)
	}
	return chat.MessageView{
		Message: m, AuthorKind: kind, AuthorParty: party, Ciphertext: ciphertext, Attachments: attached, Following: !m.Reply(),
		SealedPoll: polls.PostedSealed(m, in, m.CreatedAt),
	}, nil
}

// sealedParts stores a sealed message's ciphertext as its first version
// and the sealed poll it is, if one, in its post's transaction.
func sealedParts(ctx context.Context, tx chat.Store, m chat.Message, in chat.NewMessage, ciphertext string) error {
	if err := tx.InsertVersion(ctx, chat.Version{MessageID: m.ID, Number: 1, Markdown: ciphertext, CreatedAt: m.CreatedAt}); err != nil {
		return err
	}
	return polls.AttachSealed(ctx, tx, m, in)
}

// Seal runs store for what a module keeps of what the caller's device
// sealed for the channel beside its messages (a document's entries), in
// the group's current epoch and generation: for whoever may post there.
// ErrStaleEpoch when the group moved on.
func (s *Service) Seal(ctx context.Context, channelID uuid.UUID, epoch int64, store func(ctx context.Context, generation int32) error) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	if !a.Joined() {
		return chat.ErrForbidden
	}
	if err := chat.CiphertextWritable(a.Channel); err != nil {
		return err
	}
	if err := s.k.MayAct(ctx, a, chat.ActOf(uuid.UUID{}, false)); err != nil {
		return err
	}
	return s.k.Admits(ctx, channelID, epoch, store)
}

// SealedIDSkew is how far a sealed message's id, which the browser
// chose, may say another time than the server's clock.
const SealedIDSkew = 5 * time.Minute

// timely refuses a browser's id whose UUIDv7 time is more than
// SealedIDSkew from now: messages are ordered and paged by id, so a member
// would otherwise place one anywhere in the history. A retry of a message
// posted already was answered before.
func (s *Service) timely(id uuid.UUID) error {
	if id == (uuid.UUID{}) {
		return nil
	}
	ms := safecast.Uint64ToInt64(binary.BigEndian.Uint64(append([]byte{0, 0}, id[:6]...)))
	if d := s.k.Now().Sub(time.UnixMilli(ms)); d > SealedIDSkew || d < -SealedIDSkew {
		return fmt.Errorf("%w: id: a UUIDv7 of now, within %s", chat.ErrInvalidInput, SealedIDSkew)
	}
	return nil
}

// sealedOnly refuses what a sealed message cannot carry: a text the server
// reads, a mark or origin it shows, and alsoInChannel off a reply.
func sealedOnly(in chat.NewMessage) error {
	switch {
	case strings.TrimSpace(in.Markdown) != "":
		return fmt.Errorf("%w: markdown: empty in an end-to-end encrypted channel; the text goes into ciphertext", chat.ErrInvalidInput)
	case in.Structured() || in.Persona != nil || in.Automation != nil || in.Command != nil || in.Origin != (chat.Origin{}) || in.AgentDepth != 0:
		return fmt.Errorf("%w: an end-to-end encrypted message carries only ciphertext and files", chat.ErrInvalidInput)
	case in.AlsoInChannel && in.ThreadRootID == (uuid.UUID{}):
		return fmt.Errorf("%w: alsoInChannel: only for a reply", chat.ErrInvalidInput)
	}
	return nil
}

// sealable checks a sealed message: a member's, in an encrypted channel
// that takes messages, with ciphertext and nothing the server would have
// to read.
func (s *Service) sealable(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.Access, string, error) {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return chat.Access{}, "", err
	}
	if !a.Joined() {
		return chat.Access{}, "", chat.ErrForbidden
	}
	if err := chat.CiphertextWritable(a.Channel); err != nil {
		return chat.Access{}, "", err
	}
	if err := s.k.MayAct(ctx, a, chat.ActOf(in.ThreadRootID, in.AlsoInChannel)); err != nil {
		return chat.Access{}, "", err
	}
	if err := sealedOnly(in); err != nil {
		return chat.Access{}, "", err
	}
	if err := in.Priority.Check(in.ThreadRootID != (uuid.UUID{})); err != nil {
		return chat.Access{}, "", err
	}
	// The poll is a pointer, so the defaults it fills in reach the post.
	if err := polls.PrepareSealed(ctx, s.k, &in); err != nil {
		return chat.Access{}, "", err
	}
	ciphertext, err := chat.NormalizeCiphertext(in.Sealed.Ciphertext)
	if err != nil {
		return chat.Access{}, "", err
	}
	a, err = s.k.WithFileLimit(ctx, a)
	return a, ciphertext, err
}

// EditSealed replaces a sealed message's ciphertext and attaches more of
// the caller's uploads; only its author may, within the edit window, in
// the group's current epoch. A nil sealed keeps the ciphertext and needs
// files to attach.
func (s *Service) EditSealed(ctx context.Context, messageID uuid.UUID, sealed *chat.Sealed, attachmentIDs ...uuid.UUID) (chat.MessageView, error) {
	if sealed == nil && len(attachmentIDs) == 0 {
		return chat.MessageView{}, fmt.Errorf("%w: ciphertext or attachmentIds: an edit changes at least one", chat.ErrInvalidInput)
	}
	m, a, err := s.k.EditableSealed(ctx, messageID)
	if err != nil {
		return chat.MessageView{}, err
	}
	if err := s.k.CheckEditable(ctx, messageID); err != nil {
		return chat.MessageView{}, err
	}
	ciphertext := ""
	if sealed != nil {
		if ciphertext, err = chat.NormalizeCiphertext(sealed.Ciphertext); err != nil {
			return chat.MessageView{}, err
		}
	}
	now := s.k.Now()
	store := func(ctx context.Context) error {
		return s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
			locked, err := lockOwnForEdit(ctx, tx, a, messageID, nil)
			if err != nil {
				return err
			}
			events.Add(chat.MessageEvent(chat.MessageEdited, locked))
			if _, err = files.Attach(ctx, tx, a, messageID, attachmentIDs); err != nil {
				return err
			}
			if err := s.newVersion(ctx, tx, locked, ciphertext, now); err != nil {
				return err
			}
			return tx.MarkEdited(ctx, messageID, now)
		})
	}
	if sealed != nil {
		err = s.k.Admits(ctx, m.ChannelID, sealed.Epoch, func(ctx context.Context, _ int32) error { return store(ctx) })
	} else {
		err = store(ctx)
	}
	if err != nil {
		return chat.MessageView{}, err
	}
	return s.k.View(ctx, messageID)
}
