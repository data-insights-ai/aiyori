// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"context"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// GroupClaims sets a person's membership in the groups a provider's
// group claim manages, at each sign-in through it (docs/explanation/user-groups.md): in those
// the claim lists, out of the others. overage is an answer whose claim
// points elsewhere for its groups (Entra's groups overage), which changes
// nothing. The groups module answers it.
type GroupClaims interface {
	ApplyClaims(ctx context.Context, providerID, userID uuid.UUID, groups []string, overage bool) error
}

// SetGroupClaims hands the service the groups module's claims; without
// it a sign-in changes no group.
func (s *Service) SetGroupClaims(c GroupClaims) { s.claims = c }

// MaxGroupClaims is how many values of a group claim count; a value has
// 1 to 255 bytes.
const MaxGroupClaims = 1000

// GroupClaimValues are a claim's values as they count: trimmed, each once,
// none empty or longer than 255 bytes, at most MaxGroupClaims.
func GroupClaimValues(values []string) []string {
	var out []string
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && len(v) <= 255 && !slices.Contains(out, v) && len(out) < MaxGroupClaims {
			out = append(out, v)
		}
	}
	return out
}

// applyClaims sets the groups of a person who signed in, never a guest's
// (no guest is in a group, docs/explanation/guests.md). It runs after the sign-in's
// commit, in the groups' own transaction, so it holds no lock of
// identity's; a failure is audited and fails no sign-in.
func (s *Service) applyClaims(ctx context.Context, p SignOnProvider, a SignOnAnswer, u identity.User) {
	if s.claims == nil || u.Role == identity.RoleGuest {
		return
	}
	if err := s.claims.ApplyClaims(ctx, p.ID, u.ID, a.Groups, a.GroupsOverage); err != nil {
		s.kernel.Audit(ctx, audit.Entry{Action: audit.GroupClaimFailed, Actor: u.ID, Target: providerTarget(p.ID), Outcome: audit.OutcomeFailure,
			Details: map[string]string{"provider": p.ID.String()}})
	}
}
