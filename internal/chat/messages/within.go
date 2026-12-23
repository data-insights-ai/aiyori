// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/chat/notices"
)

// MentionWithin tells people that by mentioned them in what a module keeps
// by the message, as far as by may post there now: those the message told
// before hear nothing again. tokens are mention tokens alone; one of the
// whole channel is refused as in a message and otherwise reaches nobody.
func (s *Service) MentionWithin(ctx context.Context, messageID, by uuid.UUID, tokens string) error {
	ctx, err := s.k.Acting(ctx, by)
	if err != nil {
		return err
	}
	active, err := s.k.Accounts().ActiveOf(ctx, []uuid.UUID{by})
	if err != nil {
		return err
	}
	if len(active) == 0 { // disabled since they wrote it
		return chat.ErrForbidden
	}
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	if !a.Joined() { // reads a public channel it left
		return chat.ErrForbidden
	}
	if err := s.k.Postable(ctx, a, chat.ActOf(m.ThreadRootID, m.AlsoInChannel)); err != nil {
		return err
	}
	set, err := s.mentions.Mentioned(ctx, a, tokens, "")
	if err != nil || len(set.People) == 0 {
		return err
	}
	return s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		if err := chat.StillMember(ctx, tx, a); err != nil {
			return err
		}
		locked, err := tx.MessageForUpdate(ctx, messageID)
		if err != nil || locked.Deleted() {
			return err
		}
		added, err := mentions.RecordWithin(ctx, tx, events, locked, set)
		if err != nil {
			return err
		}
		return notices.MentionedWithin(ctx, tx, locked, by, s.k.Now(), added)
	})
}
