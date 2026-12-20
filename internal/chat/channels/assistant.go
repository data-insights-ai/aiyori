// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// withAssistant applies the assistant setting to c, in the transaction
// that changes it. Only an admin of the workspace sets it, and not with a
// key limited to channels: observe mode sends every message to a
// provider and spends the channel side's money, which may be the
// organization's key (docs/explanation/assistants.md#who-pays). An encrypted channel answers mentions
// only, since its text is not on the server (ADR 0006). The observer is
// an enabled assistant (anAssistant) that is a member of the channel.
func (s *Service) withAssistant(ctx context.Context, tx Store, a chat.Access, c chat.Channel, set chat.AssistantSetting) (chat.Channel, error) {
	if !a.Caller.ActsAsAdmin() {
		return chat.Channel{}, fmt.Errorf("%w: only admins set the assistant mode, and not with a key limited to channels", chat.ErrForbidden)
	}
	switch set.Mode {
	case chat.AssistantOff, chat.AssistantMention, chat.AssistantObserve:
	default:
		return chat.Channel{}, fmt.Errorf("%w: assistantMode: off, mention or observe", chat.ErrInvalidInput)
	}
	if (set.Mode == chat.AssistantObserve) != (set.ObserverID != uuid.UUID{}) {
		return chat.Channel{}, fmt.Errorf("%w: observerId: observe mode names its assistant, the others none", chat.ErrInvalidInput)
	}
	if set.Mode != chat.AssistantMention && c.Encrypted {
		return chat.Channel{}, fmt.Errorf("%w: assistantMode: an end-to-end encrypted channel answers mentions only", chat.ErrConflict)
	}
	if set.Mode == chat.AssistantObserve {
		if err := s.anAssistant(ctx, set.ObserverID); err != nil {
			return chat.Channel{}, err
		}
		if _, err := tx.Member(ctx, c.ID, set.ObserverID); err != nil {
			return chat.Channel{}, fmt.Errorf("%w: observerId: the assistant is no member of the channel", chat.ErrConflict)
		}
	}
	// Setting it ends any pause (Resume now), as a lift: a refusal of
	// billing from before pauses no more.
	c.AssistantMode, c.ObserverID, c.ObservePause, c.ObservePauseLiftedAt = set.Mode, set.ObserverID, chat.ObservePause{}, s.k.Now()
	return c, nil
}

// anAssistant checks that id is an enabled assistant; identity answers
// in the channel's transaction (ctx).
func (s *Service) anAssistant(ctx context.Context, id uuid.UUID) error {
	kinds, err := s.k.Accounts().Kinds(ctx, []uuid.UUID{id})
	if err != nil {
		return fmt.Errorf("look up the observer: %w", err)
	}
	active, err := s.k.Accounts().ActiveOf(ctx, []uuid.UUID{id})
	if err != nil {
		return fmt.Errorf("look up the observer: %w", err)
	}
	if kinds[id] != identity.KindAssistant || !slices.Contains(active, id) {
		return fmt.Errorf("%w: observerId: an enabled assistant", chat.ErrInvalidInput)
	}
	return nil
}
