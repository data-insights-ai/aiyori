// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups

import (
	"context"
	"slices"
	"uuid"
)

// MemberOf lists the groups the account is in, by handle, for the
// person's export. It checks no caller; compliance does.
func (s *Service) MemberOf(ctx context.Context, userID uuid.UUID) ([]Group, error) {
	all, err := s.p.Store.All(ctx)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	ids := make([]uuid.UUID, len(all))
	for i, g := range all {
		ids[i] = g.ID
	}
	members, err := s.p.Store.Members(ctx, ids)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(g Group) bool { return !slices.Contains(members[g.ID], userID) }), nil
}

// EraseMember takes an erased account out of every group; a demo
// visitor's groups go too, as the account itself goes afterwards, with
// their channel links. Groups a person created stay, with the erased
// account as their creator, and the links the account made as their
// manager go (docs/explanation/user-groups.md). It checks no caller; the erasure runs it again
// until it succeeds.
func (s *Service) EraseMember(ctx context.Context, userID uuid.UUID, visitor bool) error {
	var own []uuid.UUID
	if visitor {
		all, err := s.p.Store.All(ctx)
		if err != nil {
			return err
		}
		for _, g := range all {
			if g.CreatedBy == userID {
				own = append(own, g.ID)
			}
		}
	}
	if err := s.p.Store.EraseMember(ctx, userID, visitor); err != nil || s.p.Channels == nil {
		return err
	}
	for _, id := range own {
		if err := s.p.Channels.Forget(ctx, id); err != nil {
			return err
		}
	}
	return s.RecheckLinker(ctx, userID, uuid.UUID{})
}
