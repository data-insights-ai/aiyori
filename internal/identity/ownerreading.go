// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"
)

// ownerReading is what a call of key reads with under handle: one
// granted owner access of the grant, its own scopes and channels together
// (never another access's), narrowed to the read scopes the grant holds
// and its channel limit. ErrOwnerHandle for anything else, or while the
// workspace switched reading for the owner off or the owner no longer
// signs in.
func (s *Service) ownerReading(ctx context.Context, w Workspace, key APIKey, account User, handle string, now time.Time) (*OwnerReading, error) {
	id, err := uuid.Parse(handle)
	if err != nil || !w.MCPOwnerReading || account.OwnerID == nil {
		return nil, ErrOwnerHandle
	}
	a, err := s.store.GrantedOwnerAccess(ctx, key.ID, id, now)
	switch {
	case errors.Is(err, ErrNotFound):
		return nil, ErrOwnerHandle
	case err != nil:
		return nil, fmt.Errorf("look up owner access: %w", err)
	}
	owner, err := s.store.UserByID(ctx, a.OwnerID)
	if err != nil {
		return nil, fmt.Errorf("look up owner: %w", err)
	}
	if _, ok, err := s.usable(ctx, owner, now); err != nil || !ok || owner.Role == RoleGuest || owner.ID != *account.OwnerID {
		return nil, cmp.Or(err, ErrOwnerHandle)
	}
	scopes, channels, ok := lent(a, key)
	if !ok {
		return nil, ErrOwnerHandle
	}
	return &OwnerReading{Handle: a.ID, Owner: owner.ID, Role: owner.Role, Scopes: scopes, Channels: channels}, nil
}

// lent is what the owner's yes a lends within the grant key: its read
// scopes the grant holds, sorted, and its channels; false when nothing.
func lent(a OwnerAccess, key APIKey) ([]string, []uuid.UUID, bool) {
	var scopes []string
	for _, scope := range a.Scopes {
		if IsReadScope(scope) && slices.Contains(key.Scopes, scope) {
			scopes = append(scopes, scope)
		}
	}
	if len(scopes) == 0 {
		return nil, nil, false
	}
	slices.Sort(scopes)
	channels, ok := lentChannels(a.Channels == nil, a.Channels, key.Channels)
	return scopes, channels, ok
}

// lentChannels are the channels the owner lent (nil: every one, when
// everywhere), never beyond the grant's own channel limit; false when
// none is left. A list never comes back nil, as nil means unlimited.
func lentChannels(everywhere bool, lent, limit []uuid.UUID) ([]uuid.UUID, bool) {
	switch {
	case everywhere && limit == nil:
		return nil, true
	case everywhere:
		return slices.Clone(limit), true
	}
	kept := slices.DeleteFunc(slices.Clone(lent), func(id uuid.UUID) bool { return limit != nil && !slices.Contains(limit, id) })
	if len(kept) == 0 {
		return nil, false
	}
	return slices.Compact(slices.SortedFunc(slices.Values(kept), uuid.UUID.Compare)), true
}
