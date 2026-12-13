// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// NewStatus is what a status is set with.
type NewStatus struct {
	Emoji string
	Text  string
	Until *time.Time
}

const (
	maxStatusEmoji = 32 // bytes: a sequence of several code points is one emoji
	maxStatusText  = 100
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
	st, err := normalizeStatus(in, now)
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

func normalizeStatus(in NewStatus, now time.Time) (Status, error) {
	emoji, text := strings.TrimSpace(in.Emoji), strings.TrimSpace(in.Text)
	if emoji == "" && text == "" {
		return Status{}, fmt.Errorf("%w: emoji or text: a status has at least one", chat.ErrInvalidInput)
	}
	if emoji != "" {
		var err error
		if emoji, err = statusEmoji(emoji); err != nil {
			return Status{}, err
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

// statusEmoji checks a status's emoji. It is the seam for the reactions'
// reactions.NormalizeEmoji (not on main yet): once it is, statusEmoji returns
// what it does, so a status and a reaction take the same emoji.
func statusEmoji(emoji string) (string, error) {
	if len(emoji) > maxStatusEmoji || strings.ContainsFunc(emoji, notEmoji) {
		return "", fmt.Errorf("%w: emoji: one emoji", chat.ErrInvalidInput)
	}
	return emoji, nil
}

// notEmoji rejects what an emoji never holds: spaces, letters, digits,
// control characters and invisible format characters other than the
// joiner and the tags that build emoji sequences (a keycap emoji's digit
// is the accepted exception not worth having).
func notEmoji(r rune) bool {
	if r == zeroWidthJoiner || r >= tagFirst && r <= tagLast {
		return false
	}
	return unicode.IsSpace(r) || unicode.IsLetter(r) || unicode.IsDigit(r) || chat.Invisible(r) || r == utf8.RuneError
}

const (
	zeroWidthJoiner = '\u200d'     // joins emoji into one: 👩‍💻
	tagFirst        = '\U000e0020' // tags spell a subdivision flag
	tagLast         = '\U000e007f'
)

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
	st, err := normalizeStatus(in, now)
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
