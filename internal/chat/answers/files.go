// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers

import (
	"context"
	"errors"

	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

// AttachToAnswer stores a file the caller's open answer made, such as a
// browser's screenshot (docs/explanation/agent-tools.md), and attaches it to that answer, so
// readers see it in the thread (answer.updated). The caller is the
// assistant the answer belongs to; it must be enabled and may still write
// there, and the workspace's limits of size and files per message hold.
// A file that cannot be attached is discarded; a held answer takes none
// (chat.ErrAnswerHeld), as everyone reads its files.
func (s *Service) AttachToAnswer(ctx context.Context, replyID uuid.UUID, in chat.Upload) (chat.Attachment, error) {
	if err := s.k.MayWrite(ctx, replyID); err != nil {
		return chat.Attachment{}, err
	}
	m, a, err := s.k.ReadMessage(ctx, replyID)
	if err != nil {
		return chat.Attachment{}, err
	}
	if err := m.ShowsMore(a.Caller.UserID); err != nil {
		return chat.Attachment{}, err
	}
	if a, err = s.k.WithFileLimit(ctx, a); err != nil {
		return chat.Attachment{}, err
	}
	att, err := s.files.Upload(ctx, m.ChannelID, in)
	if err != nil {
		return chat.Attachment{}, err
	}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		reply, err := tx.MessageForUpdate(ctx, replyID)
		if err != nil {
			return err
		}
		if err := reply.ShowsMore(a.Caller.UserID); err != nil {
			return err
		}
		if _, err := files.Attach(ctx, tx, a, replyID, []uuid.UUID{att.ID}); err != nil {
			return err
		}
		events.Add(chat.MessageEvent(chat.AnswerUpdated, reply))
		return nil
	})
	if err != nil {
		return chat.Attachment{}, errors.Join(err, s.files.Discard(ctx, att.ID))
	}
	att.MessageID = replyID
	return att, nil
}
