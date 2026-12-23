// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// NewStatus is what a status is set with.
type NewStatus struct {
	Emoji string
	Text  string
	Until *time.Time
}

const (
	maxStatusText = 100
	// statusEvery is the shortest time between two status changes of one
	// account: each one is a state every watcher of theirs hears.
	statusEvery = 5 * time.Second
)

// statusAllowed refuses a second status change within statusEvery. The
// limit lives with presence in Redis (WithLive); without it there is none.
func (s *Service) statusAllowed(ctx context.Context, userID uuid.UUID) error {
	if s.live == nil {
		return nil
	}
	ok, err := s.live.Allow(ctx, "status:"+userID.String(), statusEvery)
	if err != nil {
		return fmt.Errorf("status limit: %w", err)
	}
	if !ok {
		return fmt.Errorf("%w: one status change per %s", chat.ErrTooSoon, statusEvery)
	}
	return nil
}

// SetStatus sets the caller's status in place of an earlier one.
func (s *Service) SetStatus(ctx context.Context, in NewStatus) (Status, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Status{}, err
	}
	now := s.k.Now()
	held, err := s.store.StatusesOf(ctx, []uuid.UUID{p.UserID}, now)
	if err != nil {
		return Status{}, err
	}
	var emoji string
	if len(held) > 0 {
		emoji = held[0].Emoji
	}
	st, err := normalizeStatus(in, emoji, now)
	if err != nil {
		return Status{}, err
	}
	st.UserID, st.UpdatedAt = p.UserID, now
	if err := s.statusAllowed(ctx, p.UserID); err != nil {
		return Status{}, err
	}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		events.Add(chat.StatusEvent(p.UserID))
		return tx.SetStatus(ctx, st)
	})
	if err != nil {
		return Status{}, err
	}
	return st, nil
}

// ClearStatus removes the caller's status.
func (s *Service) ClearStatus(ctx context.Context) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if err := s.statusAllowed(ctx, p.UserID); err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		events.Add(chat.StatusEvent(p.UserID))
		return tx.DeleteStatus(ctx, p.UserID)
	})
}

// normalizeStatus checks a status. The emoji the person has already (held)
// passes as it is: releases before 0.5.1 took more than one.
func normalizeStatus(in NewStatus, held string, now time.Time) (Status, error) {
	emoji, text := strings.TrimSpace(in.Emoji), strings.TrimSpace(in.Text)
	if emoji == "" && text == "" {
		return Status{}, fmt.Errorf("%w: emoji or text: a status has at least one", chat.ErrInvalidInput)
	}
	if emoji != "" && emoji != held {
		var one bool
		if emoji, one = reactions.NormalizeEmoji(emoji); !one {
			return Status{}, fmt.Errorf("%w: emoji: one emoji as its characters", chat.ErrInvalidInput)
		}
	}
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > maxStatusText || strings.ContainsFunc(text, chat.Invisible) {
		return Status{}, fmt.Errorf("%w: text: up to %d characters on one line", chat.ErrInvalidInput, maxStatusText)
	}
	if in.Until != nil && !in.Until.After(now) {
		return Status{}, fmt.Errorf("%w: until: in the future", chat.ErrInvalidInput)
	}
	return Status{Emoji: emoji, Text: text, Until: in.Until}, nil
}

// Status is what a person says about themselves beside their name: an
// emoji, a text, or both, until a time or until they clear it. Everyone
// signed in sees it, as they see the name.
type Status struct {
	UserID    uuid.UUID
	Emoji     string
	Text      string
	Until     *time.Time
	UpdatedAt time.Time
}

// ImportStatus brings a person's status over from another chat
// (internal/modules/imports) while they have none: one they set in
// Aiyori stays. One that has ended by now is left out. True when it was
// set; it tells nobody, StatusesImported does for all of a step.
// It checks no caller and has no rate limit: the imports module allows
// only admins.
func (s *Service) ImportStatus(ctx context.Context, userID uuid.UUID, in NewStatus) (bool, error) {
	now := s.k.Now()
	if in.Until != nil && !in.Until.After(now) {
		return false, nil
	}
	st, err := normalizeStatus(in, "", now)
	if err != nil {
		return false, err
	}
	st.UserID, st.UpdatedAt = userID, now
	return s.store.SetStatusIfNone(ctx, st)
}

// StatusesImported tells the watchers of ids that their statuses changed,
// after an import set them.
func (s *Service) StatusesImported(ctx context.Context, ids []uuid.UUID) error {
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, _ Store, events *chat.Events) error {
		for _, id := range ids {
			events.Add(chat.StatusEvent(id))
		}
		return nil
	})
}
