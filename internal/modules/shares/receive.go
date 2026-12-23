// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/data-insights-ai/aiyori/internal/chat"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// The receiving side of a shared channel: what the other side sent is
// checked and applied to the copies here, through chat as the share's
// account.

// VerifyShareEvent checks what the other side of a shared channel sent,
// the only credential of its request (the endpoint's Verify): the
// event's signature with the share's secret, within egress.ReplayWindow;
// an unknown share, one not connected and a wrong signature answer the
// same ErrBadToken.
func (s *Service) VerifyShareEvent(ctx context.Context, shareID uuid.UUID, event, timestamp, signature string) error {
	sh, err := s.connected(ctx, shareID)
	if err != nil {
		return err
	}
	secret, err := s.shareSecret(ctx, sh)
	if err != nil {
		return err
	}
	if egress.Verify(secret, []byte(event), timestamp, signature, s.now()) != nil {
		return ErrBadToken
	}
	return nil
}

// connected is a share that is connected; ErrBadToken for any other.
func (s *Service) connected(ctx context.Context, shareID uuid.UUID) (Share, error) {
	sh, err := s.p.Store.ShareByID(ctx, shareID)
	if errors.Is(err, ErrNotFound) || err == nil && sh.State != ShareActive {
		return Share{}, ErrBadToken
	}
	return sh, err
}

// ReceiveShareEvent applies an event VerifyShareEvent accepted. Its
// messages go through chat as the share's account, so this side's rules
// hold: an edit or deletion outside this side's windows, or one the
// channel no longer takes, is dropped. Members and types it does not
// know are ignored; an event of a protocolVersion newer than this side's
// is ErrConflict, which the sender retries.
func (s *Service) ReceiveShareEvent(ctx context.Context, shareID uuid.UUID, event string) error {
	sh, err := s.connected(ctx, shareID) // ended since it verified: ErrBadToken
	if err != nil {
		return err
	}
	// Only a verified event counts against its share: a forger cannot
	// use up the other side's budget (unverified ones meet the limit per
	// address).
	if ok, _, err := s.p.Limiter.Allow(ctx, "share:"+shareID.String()); err != nil || !ok {
		return errors.Join(ErrRateLimited, err)
	}
	var ev shareEvent
	if err := json.Unmarshal([]byte(event), &ev); err != nil || ev.ID == (uuid.UUID{}) {
		return invalid("event", "an event of a shared channel")
	}
	if ev.Version > speaks {
		// Its meaning may differ from what this side knows: the sender
		// tries again, and an update of this side takes it.
		return fmt.Errorf("%w: protocolVersion %d is newer than this side's %d", ErrConflict, ev.Version, speaks)
	}
	if fresh, err := s.p.Store.ReceiveShareEvent(ctx, sh.ID, ev.ID, s.now()); err != nil || !fresh {
		return err // an id seen before: a replay, already applied
	}
	return s.apply(ctx, sh, ev)
}

func (s *Service) apply(ctx context.Context, sh Share, ev shareEvent) error {
	as := asAccount(ctx, sh.AccountID)
	switch ev.Type {
	case eventMessage:
		if ev.Message == nil {
			return invalid("event", "an event of a shared channel")
		}
		return dropRefused(s.applyMessage(as, sh, *ev.Message))
	case eventAuthorRemoved:
		return dropRefused(s.p.Chat.ForgetOriginAuthor(as, sh.ChannelID, ev.AuthorID))
	case eventEnded:
		return s.endedByPeer(ctx, sh)
	}
	// A type a newer side added (protocolVersion): taken and ignored, so
	// its sender does not give up on what it sends after it.
	return nil
}

// endedByPeer ends the share here when the other side ended it.
func (s *Service) endedByPeer(ctx context.Context, sh Share) error {
	if err := s.endShare(ctx, sh); err != nil {
		return err
	}
	s.recordPeerShare(ctx, sh, "ended")
	return nil
}

// applyMessage posts, edits or deletes the copy of a relayed message.
func (s *Service) applyMessage(ctx context.Context, sh Share, msg relayedMessage) error {
	local, err := s.p.Chat.MessageByOrigin(ctx, sh.ChannelID, msg.ID)
	switch {
	case errors.Is(err, chat.ErrNotFound) && msg.Deleted:
		return nil
	case errors.Is(err, chat.ErrNotFound):
		// A copy retention deleted here stays deleted, edits or not.
		if expired, err := s.p.Chat.OriginExpired(ctx, sh.ChannelID, msg.ID); err != nil || expired {
			return err
		}
		return s.relayNew(ctx, sh, msg)
	case err != nil:
		return err
	case msg.Deleted:
		if local.Deleted() {
			return nil
		}
		return s.p.Chat.Delete(ctx, local.ID)
	}
	text := mentions.Escape(msg.Markdown)
	if local.Deleted() || local.Markdown == text || !msg.ChangedAt.After(local.Origin.ChangedAt) {
		return nil
	}
	return s.p.Chat.EditRelayed(ctx, local.ID, text, msg.ChangedAt, msg.NoPreviews)
}

// relayNew posts the first copy of a relayed message, in its thread when
// it is a reply; ErrConflict while the thread's first message has not
// arrived, so the other side tries again.
func (s *Service) relayNew(ctx context.Context, sh Share, msg relayedMessage) error {
	in := chat.NewMessage{
		Markdown:   mentions.Escape(msg.Markdown),
		Origin:     chat.Origin{ID: msg.ID, AuthorID: msg.AuthorID, AuthorName: plainName(msg.AuthorName), ChangedAt: msg.ChangedAt},
		NoPreviews: msg.NoPreviews,
	}
	if msg.ThreadRootID != (uuid.UUID{}) {
		root, err := s.threadRoot(ctx, sh, msg)
		if err != nil {
			return err
		}
		in.ThreadRootID = root
	}
	_, err := s.p.Chat.Post(ctx, sh.ChannelID, in)
	if errors.Is(err, chat.ErrConflict) && !errors.Is(err, chat.ErrArchived) {
		return nil // a copy posted meanwhile (messages_origin_id)
	}
	return err
}

// threadRoot is the id here of the thread a relayed reply is in; none
// when that first message was deleted here, retention took it or it is no
// message of the channel written here, so the reply stands alone rather
// than being lost. ErrConflict while it has not arrived yet.
func (s *Service) threadRoot(ctx context.Context, sh Share, msg relayedMessage) (uuid.UUID, error) {
	if msg.ThreadRootHere {
		root, err := s.p.Chat.Message(ctx, msg.ThreadRootID)
		if chat.Unreadable(err) {
			return uuid.UUID{}, nil
		}
		if err != nil {
			return uuid.UUID{}, err
		}
		if root.ChannelID != sh.ChannelID || root.Relayed() || root.Deleted() {
			return uuid.UUID{}, nil
		}
		return root.ID, nil
	}
	root, err := s.p.Chat.MessageByOrigin(ctx, sh.ChannelID, msg.ThreadRootID)
	if errors.Is(err, chat.ErrNotFound) {
		if expired, err := s.p.Chat.OriginExpired(ctx, sh.ChannelID, msg.ThreadRootID); err != nil || expired {
			return uuid.UUID{}, err
		}
		return uuid.UUID{}, fmt.Errorf("%w: the thread's first message has not arrived", ErrConflict)
	}
	if err != nil || root.Deleted() {
		return uuid.UUID{}, err
	}
	return root.ID, nil
}

// dropRefused turns this side's refusal of a relayed change into done:
// the other side must not retry what this side's rules do not take.
func dropRefused(err error) error {
	for _, refused := range []error{chat.ErrExpired, chat.ErrForbidden, chat.ErrArchived, chat.ErrInvalidInput, chat.ErrNotFound, ErrInvalidInput} {
		if errors.Is(err, refused) {
			return nil
		}
	}
	return err
}
