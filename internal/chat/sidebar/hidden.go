// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sidebar

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Hide closes a direct or group conversation in the caller's sidebar, as
// Mattermost's "Close conversation" and Slack's "Hide" do: only for them,
// until a message is posted in it (chat.ChannelView.Hidden) or they open
// it again (Show, or opening the direct conversation). A channel is left,
// not closed (ErrConflict). The caller's devices hear channels.changed.
func (s *Service) Hide(ctx context.Context, channelID uuid.UUID) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	if !a.Joined() {
		return chat.ErrForbidden
	}
	if a.Channel.Kind != chat.KindDirect {
		return fmt.Errorf("%w: channelId: a channel is left, not closed", chat.ErrConflict)
	}
	return s.k.InTx(ctx, func(ctx context.Context, tx chat.Store, events *chat.Events) error {
		if err := tx.HideConversation(ctx, channelID, a.Caller.UserID, s.k.Now()); err != nil {
			return err
		}
		events.ToMembers([]chat.Member{{ChannelID: channelID, UserID: a.Caller.UserID}})
		return nil
	})
}

// Show shows a conversation the caller closed again; nothing changes for
// one that is shown.
func (s *Service) Show(ctx context.Context, channelID uuid.UUID) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	if !a.Joined() {
		return chat.ErrForbidden
	}
	return s.k.Show(ctx, channelID, a.Caller.UserID)
}
