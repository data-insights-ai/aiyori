// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package claims is the groups a sign-on provider's group claim manages
// (docs/explanation/user-groups.md): an admin marks a group with the value that names it in the
// provider's claim (the OIDC groups claim, the SAML groups attribute), and
// each sign-in through the provider sets the person's membership in that
// provider's marked groups. A group is managed by SCIM or by a claim,
// never both, and a claim never changes a SCIM group. It builds on the
// groups module's root (Join, Part).
package claims

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
)

// Service sets claim-managed groups' members.
type Service struct {
	p      groups.Ports
	groups *groups.Service
}

// New builds the part on the module's service and its ports.
func New(service *groups.Service) *Service { return &Service{p: service.Ports(), groups: service} }

// errNoProvider refuses a claim of a provider that does not exist.
var errNoProvider = fmt.Errorf("%w: providerId: no such sign-on provider", identity.ErrInvalidInput)

// SetClaim marks the group as managed by the provider's claim value, or
// clears the mark (nil provider); admins only. A SCIM-managed group takes
// none (ErrConflict). The members stay until the people sign in again.
func (s *Service) SetClaim(ctx context.Context, groupID uuid.UUID, providerID *uuid.UUID, claim string) (groups.Group, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return groups.Group{}, err
	}
	if !p.ActsAsAdmin() {
		return groups.Group{}, identity.ErrForbidden
	}
	claim = strings.TrimSpace(claim)
	if err := s.checkClaim(ctx, providerID, claim); err != nil {
		return groups.Group{}, err
	}
	err = s.p.Store.InTx(ctx, func(ctx context.Context, tx groups.Store) error {
		g, err := tx.ForUpdate(ctx, groupID)
		if err != nil {
			return err
		}
		if g.ManagedBy != nil {
			return fmt.Errorf("%w: the group is managed over SCIM; a claim manages none of it", identity.ErrConflict)
		}
		if err := tx.SetClaim(ctx, groupID, providerID, claim, s.p.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, groupID)
	})
	if err != nil {
		return groups.Group{}, err
	}
	details := map[string]string{}
	if providerID != nil {
		details["provider"], details["claim"] = providerID.String(), claim
	}
	s.p.Audit.Record(ctx, audit.Entry{Action: audit.GroupClaimSet, Target: target(groupID), Actor: p.UserID, KeyID: p.KeyID, Details: details})
	return s.groups.Group(ctx, groupID)
}

func (s *Service) checkClaim(ctx context.Context, providerID *uuid.UUID, claim string) error {
	if providerID == nil {
		return nil
	}
	if claim == "" || len(claim) > 255 {
		return fmt.Errorf("%w: claim: 1 to 255 bytes", identity.ErrInvalidInput)
	}
	if s.p.Providers == nil {
		return errNoProvider
	}
	names, err := s.p.Providers.ProviderNames(ctx)
	if err != nil {
		return err
	}
	if _, ok := names[*providerID]; !ok {
		return errNoProvider
	}
	return nil
}

// change is one membership a claim changed.
type change struct {
	group uuid.UUID
	added bool
}

// ApplyClaims implements signon.GroupClaims: after a sign-in through the
// provider, the person is in each of its claim-managed groups whose value
// the claim lists and out of the others; a guest or a disabled account in
// none. The provider's groups are locked in id order, so two sign-ins at
// once wait on each other the same way. An overage (the claim pointed
// elsewhere for its groups) changes nothing and is audited.
func (s *Service) ApplyClaims(ctx context.Context, providerID, userID uuid.UUID, values []string, overage bool) error {
	if overage {
		s.p.Audit.Record(ctx, audit.Entry{Action: audit.GroupClaimFailed, Actor: userID, Outcome: audit.OutcomeFailure,
			Details: map[string]string{"provider": providerID.String(), "reason": "overage"}})
		return nil
	}
	insiders, err := s.p.People.InsidersOf(ctx, []uuid.UUID{userID})
	if err != nil {
		return err
	}
	var done []change
	err = s.p.Store.InTx(ctx, func(ctx context.Context, tx groups.Store) error {
		done = done[:0]
		claimed, err := tx.ClaimGroups(ctx, providerID)
		if err != nil {
			return err
		}
		for _, g := range claimed {
			c, err := s.apply(ctx, tx, g, userID, len(insiders) == 1 && slices.Contains(values, g.Claim))
			if err != nil {
				return err
			}
			if c != nil {
				done = append(done, *c)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, c := range done {
		action := audit.GroupMemberRemoved
		if c.added {
			action = audit.GroupMemberAdded
		}
		s.p.Audit.Record(ctx, audit.Entry{Action: action, Target: target(c.group), Actor: userID,
			Details: map[string]string{"user": userID.String(), "reason": "claim", "provider": providerID.String()}})
	}
	return nil
}

// apply puts the person in the group or out of it; nil when that changed
// nothing.
func (s *Service) apply(ctx context.Context, tx groups.Store, g groups.Group, userID uuid.UUID, in bool) (*change, error) {
	var changed bool
	var err error
	if in {
		changed, err = groups.Join(ctx, tx, g.ID, userID, s.p.Now())
	} else {
		changed, err = groups.Part(ctx, tx, g.ID, userID)
	}
	if err != nil || !changed {
		return nil, err
	}
	return &change{group: g.ID, added: in}, tx.Emit(ctx, g.ID)
}

func target(id uuid.UUID) string { return "groups/" + id.String() }
