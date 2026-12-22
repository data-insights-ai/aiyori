// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package capabilities

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// skills are the skills of r's scopes, and in a channel the caller's own
// too, which apply only in their direct conversations: each active when
// the run would read it, else why not. One the run would not read shows
// only to whoever manages its scope (the caller's own always): the
// others see what the run reads, not what waits for approval.
func (s *Service) skills(ctx context.Context, r runScope, p identity.Principal) ([]Skill, error) {
	scopes := r.skillScopes()
	scopes.PersonID = r.person
	all, err := s.p.Skills.InScopes(ctx, scopes)
	if err != nil {
		return nil, err
	}
	read, err := s.p.Skills.Applicable(ctx, r.skillScopes())
	if err != nil {
		return nil, err
	}
	active := map[uuid.UUID]bool{}
	for _, c := range read {
		active[c.ID] = true
	}
	manages := map[skills.Scope]bool{}
	out := make([]Skill, 0, len(all))
	for _, sk := range all {
		if !active[sk.ID] {
			m, seen := manages[sk.Scope]
			if !seen {
				m = s.p.Skills.Manages(ctx, p, sk.Scope, sk.OwnerID) == nil
				manages[sk.Scope] = m
			}
			if !m {
				continue
			}
		}
		out = append(out, Skill{Skill: sk, Approved: sk.Approved(), Reason: skillReason(sk, active[sk.ID], r)})
	}
	return out, nil
}

func skillReason(sk skills.Skill, read bool, r runScope) Reason {
	switch {
	case read:
		return Active
	case sk.Scope == skills.ScopePerson && !r.direct():
		return DirectOnly
	case !sk.Approved():
		return WaitingForApproval
	default:
		// Another skill of its name takes its place, or the run lists
		// enough skills already.
		return Shadowed
	}
}

// connectors are the catalog's entries as r would find them; the
// caller's own accounts only where their key may read connectors.
func (s *Service) connectors(ctx context.Context, r runScope, p identity.Principal) ([]Connector, error) {
	all, err := s.p.Connectors.Available(ctx, r.connectorRun(), r.person)
	if err != nil {
		return nil, err
	}
	out := make([]Connector, len(all))
	for i, a := range all {
		if !p.Allows(identity.ScopeConnectorRead) {
			a.Mine = nil
		}
		out[i] = Connector{Available: a, Reason: availabilityReason(a, p)}
	}
	return out, nil
}

func availabilityReason(a connectors.Available, p identity.Principal) Reason {
	switch a.Availability {
	case connectors.AvailableActive:
		// A key needs the scope of at least one of its tools.
		if len(a.Needs) > 0 && !slices.ContainsFunc(a.Needs, p.Allows) {
			return KeyLacksScope
		}
		return Active
	case connectors.AvailableDisabled:
		return Disabled
	case connectors.AvailableNotBound:
		return NotBound
	case connectors.AvailableRestricted:
		return Restricted
	default:
		return NotConnected
	}
}

// hooks are the rules r passes, and in a channel the caller's own too,
// which apply only in their direct conversations but for their trust
// rules, which hold wherever they ask (docs/explanation/trust-rules.md); in full only of a scope
// the caller manages, else their scope, action, tools and level alone.
func (s *Service) hooks(ctx context.Context, r runScope) ([]Hook, error) {
	scope := r.hookScope()
	scope.PersonID = r.person
	all, err := s.p.Hooks.Applying(ctx, scope)
	if err != nil {
		return nil, err
	}
	manages := map[hooks.Scope]bool{}
	out := make([]Hook, len(all))
	for i, h := range all {
		m, seen := manages[h.Scope]
		if !seen {
			m = s.p.Hooks.Manages(ctx, h.Scope, h.OwnerID)
			manages[h.Scope] = m
		}
		if !m {
			h = hooks.Hook{Scope: h.Scope, Action: h.Action, Tools: h.Tools, Trust: hooks.Trust{Level: h.Trust.Level}}
		}
		out[i] = Hook{Hook: h, Full: m, Reason: Active}
		if h.Scope == hooks.ScopePerson && h.Action != hooks.ActionTrust && !r.direct() {
			out[i].Reason = DirectOnly
		}
	}
	return out, nil
}
