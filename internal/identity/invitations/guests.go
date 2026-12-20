// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A guest's invitation (docs/explanation/guests.md) names 1 to MaxGuestChannels channels and
// an end of 1 to MaxGuestDays days from now, DefaultGuestDays without one.
const (
	MaxGuestChannels = 20
	MaxGuestDays     = 365
	DefaultGuestDays = 90
)

// GuestTerms are what a guest's invitation grants: the channels it joins
// on accepting, and when its access ends (nil: DefaultGuestDays from now).
type GuestTerms struct {
	ChannelIDs []uuid.UUID
	Until      *time.Time
}

// guestTerms checks a row's terms: none but for a guest, and for a guest
// channels the inviting admin reads and an end within the bounds.
func (s *Service) guestTerms(ctx context.Context, caller identity.Principal, row InviteRequest) (GuestTerms, error) {
	if row.Role != identity.RoleGuest {
		if len(row.Guest.ChannelIDs) > 0 || row.Guest.Until != nil {
			return GuestTerms{}, fmt.Errorf("%w: channelIds: only a guest is invited to channels", identity.ErrInvalidInput)
		}
		return GuestTerms{}, nil
	}
	ids := slices.Compact(slices.SortedFunc(slices.Values(row.Guest.ChannelIDs), uuid.UUID.Compare))
	if len(ids) == 0 || len(ids) > MaxGuestChannels {
		return GuestTerms{}, fmt.Errorf("%w: channelIds: 1 to %d channels", identity.ErrInvalidInput, MaxGuestChannels)
	}
	if err := s.readsAll(ctx, caller.UserID, ids); err != nil {
		return GuestTerms{}, err
	}
	now := s.kernel.Now()
	until := now.AddDate(0, 0, DefaultGuestDays)
	if row.Guest.Until != nil {
		until = *row.Guest.Until
	}
	if until.Before(now.AddDate(0, 0, 1)) || until.After(now.AddDate(0, 0, MaxGuestDays)) {
		return GuestTerms{}, fmt.Errorf("%w: guestUntil: 1 to %d days from now", identity.ErrInvalidInput, MaxGuestDays)
	}
	return GuestTerms{ChannelIDs: ids, Until: &until}, nil
}

// readsAll refuses a channel the inviting admin does not read or that is
// a direct conversation, as one that does not exist.
func (s *Service) readsAll(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) error {
	channels := s.kernel.Channels()
	if channels == nil {
		return fmt.Errorf("%w: channelIds: no channel can be named here", identity.ErrInvalidInput)
	}
	for _, id := range ids {
		ok, err := channels.Invitable(ctx, userID, id)
		if err != nil {
			return fmt.Errorf("check the channels: %w", err)
		}
		if !ok {
			return fmt.Errorf("%w: channelIds: %s is no channel you read", identity.ErrInvalidInput, id)
		}
	}
	return nil
}

// errNoGuestTerms refuses the operator's recovery of a guest whose access
// or channels are not stored: an admin invites the person again.
var errNoGuestTerms = fmt.Errorf("%w: email: the guest's access is not stored; an admin invites them again", identity.ErrInvalidInput)

// guestRecovery gives the operator's invitation of an existing guest the
// terms the guest has: its end and the channels of the invitation it
// accepted last. The store requires both of a guest's invitation; the
// invitation adds a passkey and changes neither (Accept).
func guestRecovery(ctx context.Context, tx Store, invite *identity.Invite, guest identity.User) error {
	access, err := tx.GuestsOf(ctx, []uuid.UUID{guest.ID})
	if err != nil {
		return fmt.Errorf("read the guest's access: %w", err)
	}
	if len(access) == 0 {
		return errNoGuestTerms
	}
	channels, err := tx.GuestChannels(ctx, guest.ID)
	switch {
	case errors.Is(err, identity.ErrNotFound), err == nil && len(channels) == 0:
		return errNoGuestTerms
	case err != nil:
		return fmt.Errorf("read the guest's channels: %w", err)
	}
	until := access[0].ExpiresAt
	invite.ChannelIDs, invite.GuestUntil = channels, &until
	return nil
}
