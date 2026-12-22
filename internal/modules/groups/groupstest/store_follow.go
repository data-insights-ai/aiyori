// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groupstest

import (
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
)

// MemberEvent is one EventMemberAdded or EventMemberRemoved written.
type MemberEvent struct {
	Group, User uuid.UUID
	Added       bool
}

// EmitMembers implements groups.Store: in a transaction only.
func (s *Store) EmitMembers(_ context.Context, groupID uuid.UUID, added bool, userIDs ...uuid.UUID) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	for _, userID := range userIDs {
		s.data().memberEvents = append(s.data().memberEvents, MemberEvent{groupID, userID, added})
	}
	return nil
}

// MemberEvents are the members' events written, in order.
func (s *Store) MemberEvents() []MemberEvent {
	defer s.lock()()
	return slices.Clone(s.data().memberEvents)
}

// Share implements groups.Store; the fake holds every transaction alone.
func (s *Store) Share(ctx context.Context, id uuid.UUID) (groups.Group, error) {
	return s.ByID(ctx, id)
}

// MemberSince implements groups.Store.
func (s *Store) MemberSince(_ context.Context, groupID, userID uuid.UUID) (time.Time, bool, error) {
	defer s.lock()()
	at, ok := s.data().members[membership{groupID, userID}]
	return at, ok, nil
}

// SetClaim implements groups.Store.
func (s *Store) SetClaim(_ context.Context, id uuid.UUID, provider *uuid.UUID, claim string, at time.Time) error {
	defer s.lock()()
	g, ok := s.data().groups[id]
	if !ok {
		return identity.ErrNotFound
	}
	if provider != nil && g.ManagedBy != nil {
		return fmt.Errorf("%w: the group is managed over SCIM", identity.ErrConflict)
	}
	for _, o := range s.data().groups {
		if provider != nil && o.ID != id && o.ClaimProvider != nil && *o.ClaimProvider == *provider && o.Claim == claim && claim != "" {
			return fmt.Errorf("%w: claim: another group of the provider has it", identity.ErrConflict)
		}
	}
	g.ClaimProvider, g.Claim, g.UpdatedAt = provider, claim, at
	if provider == nil {
		g.Claim = ""
	}
	s.data().groups[id] = g
	return nil
}

// ClaimGroups implements groups.Store.
func (s *Store) ClaimGroups(_ context.Context, providerID uuid.UUID) ([]groups.Group, error) {
	defer s.lock()()
	var out []groups.Group
	for _, g := range s.data().groups {
		if g.ClaimProvider != nil && *g.ClaimProvider == providerID {
			out = append(out, g)
		}
	}
	slices.SortFunc(out, func(a, b groups.Group) int { return a.ID.Compare(b.ID) })
	return out, nil
}

// ManagedOf implements groups.Store.
func (s *Store) ManagedOf(_ context.Context, providerID, userID uuid.UUID) ([]groups.Group, error) {
	defer s.lock()()
	var out []groups.Group
	for _, g := range s.data().groups {
		if _, in := s.data().members[membership{g.ID, userID}]; in && g.ManagedBy != nil && *g.ManagedBy == providerID {
			out = append(out, g)
		}
	}
	slices.SortFunc(out, func(a, b groups.Group) int { return a.ID.Compare(b.ID) })
	return out, nil
}

// Event is a MemberEvent, for a test's wanted list.
func Event(groupID, userID uuid.UUID, added bool) MemberEvent {
	return MemberEvent{Group: groupID, User: userID, Added: added}
}
