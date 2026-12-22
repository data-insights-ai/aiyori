// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

// Adds another module checks first and may take back: an applied
// template's membership part (docs/explanation/templates.md). The caller may take back only
// the membership their own add created, not one that was there before or
// was added again since; nobody acts as the added account.

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// MayAddMember checks, without adding anyone, that the caller may add
// userID as AddMember would, and reports whether it is a member already.
// userID is zero for an account not yet created (an assistant a template
// creates, docs/explanation/templates.md): only the caller's right to add and, when the new
// account is a person's service account, that its owner is a member are
// checked then.
func (s *Service) MayAddMember(ctx context.Context, channelID, userID, owner uuid.UUID) (bool, error) {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return false, err
	}
	if err := mayAdd(a); err != nil {
		return false, err
	}
	if userID == (uuid.UUID{}) {
		return false, ownerIsMember(ctx, s.store, channelID, owner)
	}
	switch _, err := s.store.Member(ctx, channelID, userID); {
	case err == nil:
		return true, nil
	case !errors.Is(err, chat.ErrNotFound):
		return false, err
	}
	if err := s.k.Active(ctx, []uuid.UUID{userID}); err != nil {
		return false, err
	}
	guests, err := s.k.Accounts().Guests(ctx, []uuid.UUID{userID})
	if err != nil {
		return false, fmt.Errorf("check guests: %w", err)
	}
	if len(guests) > 0 && !a.Caller.ActsAsAdmin() {
		return false, chat.ErrForbidden
	}
	if owner, err = s.k.Accounts().ServiceAccountOwner(ctx, userID); err != nil {
		return false, fmt.Errorf("look up the account's owner: %w", err)
	}
	return false, ownerIsMember(ctx, s.store, channelID, owner)
}

// AddNewMember adds userID as AddMember does and reports whether this
// call added it. An account that is a member already is left as it is,
// with no system message: the caller has nothing of its own to take back
// (TakeBackAdd).
func (s *Service) AddNewMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, bool, error) {
	a, m, err := s.toAdd(ctx, channelID, userID)
	if err != nil {
		return chat.Member{}, false, err
	}
	added, err := s.addMember(ctx, a, m, mayAdd, true)
	if err != nil {
		return chat.Member{}, false, err
	}
	m, err = s.store.Member(ctx, channelID, userID)
	return m, added, err
}

// TakeBackAdd takes userID out of the channel when the caller added this
// very membership: AddedBy is the caller and it joined at joinedAt, so
// one added again since, by anyone, stays. A member may, although only
// owners and admins remove others; it never removes an owner. A
// membership already gone is chat.ErrNotFound.
func (s *Service) TakeBackAdd(ctx context.Context, channelID, userID uuid.UUID, joinedAt time.Time) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if errors.Is(err, chat.ErrNotFound) {
		// A channel the caller no longer reads (they left it) still holds
		// the membership: refused, not gone. Only a channel that is not
		// there is.
		if _, err := s.store.ChannelByID(ctx, channelID); err != nil {
			return err
		}
		return chat.ErrForbidden
	}
	if err != nil {
		return err
	}
	if a.Channel.Kind == chat.KindDirect || a.Caller.UserID == (uuid.UUID{}) {
		return chat.ErrForbidden
	}
	ownAdd := func(ctx context.Context, tx Store) error {
		// The channel's lock first, as RemoveIn takes it, which a removal
		// and an add wait for: the membership checked is the one deleted.
		if _, err := tx.ChannelForUpdate(ctx, channelID); err != nil {
			return err
		}
		m, err := tx.Member(ctx, channelID, userID)
		if err != nil {
			return err
		}
		if m.AddedBy != a.Caller.UserID || !m.JoinedAt.Equal(joinedAt) || m.Role == chat.RoleOwner {
			return chat.ErrForbidden
		}
		return nil
	}
	if err := s.removeMemberWith(ctx, a.Caller, channelID, userID, true, ownAdd); err != nil {
		return err
	}
	s.k.Record(ctx, a.Caller, audit.MemberRemoved, chat.MemberTarget(channelID, userID), map[string]string{"self": "false", "takenBack": "true"})
	return nil
}
