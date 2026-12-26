// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates

// The workspace's policy for templates (docs/explanation/templates.md,
// "Policy and limits"): open by default, admins narrow it.

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Who is whom the policy lets do something: every member, or admins alone.
type Who string

// The values of Who.
const (
	Everyone Who = "everyone"
	Admins   Who = "admins"
)

func (w Who) allows(p identity.Principal) bool { return w == Everyone || p.ActsAsAdmin() }

// Limits bound the written templates and a channels parameter's values.
type Limits struct{ PerPerson, Workspace, DefinitionBytes, Parts, Channels int }

// DefaultLimits are a policy's until an admin sets one, Ceilings the most
// an admin may set: a definition's are the release's own.
var (
	DefaultLimits = Limits{
		PerPerson: 50, Workspace: 500, DefinitionBytes: definition.MaxBytes, Parts: definition.MaxParts, Channels: definition.MaxTargets,
	}
	Ceilings = Limits{
		PerPerson: 500, Workspace: 5000, DefinitionBytes: definition.MaxBytes, Parts: definition.MaxParts, Channels: definition.MaxTargets,
	}
)

// minDefinitionBytes is the least DefinitionBytes: room for a definition.
const minDefinitionBytes = 1 << 10

// Policy is the workspace's policy for templates.
type Policy struct {
	// Version counts the changes; 0 is the default, which no admin set.
	Version int
	// Apply is who applies templates; WritePerson and WriteWorkspace who
	// writes those of each scope.
	Apply, WritePerson, WriteWorkspace Who
	// Hidden are the shipped templates nobody is offered, by id, sorted.
	Hidden []string
	Limits Limits
	// UpdatedBy is the admin who set it; zero for the default or once they
	// were erased.
	UpdatedBy uuid.UUID
	UpdatedAt time.Time
}

// DefaultPolicy holds until an admin sets one.
func DefaultPolicy() Policy {
	return Policy{Apply: Everyone, WritePerson: Everyone, WriteWorkspace: Everyone, Hidden: []string{}, Limits: DefaultLimits}
}

func (pol Policy) mayWrite(p identity.Principal, scope Scope) bool {
	if scope == ScopeWorkspace {
		return pol.WriteWorkspace.allows(p)
	}
	return pol.WritePerson.allows(p)
}

// Viewer is what the policy lets a caller do.
type Viewer struct{ MayApply, MayWritePerson, MayWriteWorkspace bool }

func (pol Policy) viewer(p identity.Principal) Viewer {
	member := p.Role != identity.RoleGuest
	return Viewer{
		MayApply: member && pol.Apply.allows(p), MayWritePerson: member && pol.mayWrite(p, ScopePerson),
		MayWriteWorkspace: member && pol.mayWrite(p, ScopeWorkspace),
	}
}

// problems are what of a definition is past l, at its path in the request.
func (l Limits) problems(raw []byte, fields map[string]any) []Problem {
	if len(raw) > l.DefinitionBytes {
		return []Problem{definition.NewProblem("/definition", workflows.CodeTooLarge, workflows.Params{"max": l.DefinitionBytes})}
	}
	if parts, _ := fields["parts"].([]any); len(parts) > l.Parts {
		return []Problem{definition.NewProblem("/definition/parts", workflows.CodeList, workflows.Params{"min": 1, "max": l.Parts})}
	}
	return nil
}

// limit is one of the limits by its name in the contract.
type limit struct {
	name  string
	value int
	least int
	most  int
}

func (l Limits) all() []limit {
	return []limit{
		{"perPerson", l.PerPerson, 1, Ceilings.PerPerson},
		{"workspace", l.Workspace, 1, Ceilings.Workspace},
		{"definitionBytes", l.DefinitionBytes, minDefinitionBytes, Ceilings.DefinitionBytes},
		{"parts", l.Parts, 1, Ceilings.Parts},
		{"channels", l.Channels, 1, Ceilings.Channels},
	}
}

// Policy is the workspace's policy, for admins alone, with every template
// the release ships.
func (s *Service) Policy(ctx context.Context) (Policy, []Template, error) {
	if _, err := admin(ctx); err != nil {
		return Policy{}, nil, err
	}
	pol, err := s.policy(ctx)
	return pol, s.allShipped(), err
}

// SetPolicy replaces the policy at in.Version, for admins alone.
func (s *Service) SetPolicy(ctx context.Context, in Policy) (Policy, []Template, error) {
	p, err := admin(ctx)
	if err != nil {
		return Policy{}, nil, err
	}
	details := map[string]string{"version": strconv.Itoa(in.Version + 1)}
	for name, who := range map[string]Who{"apply": in.Apply, "writePerson": in.WritePerson, "writeWorkspace": in.WriteWorkspace} {
		if who != Everyone && who != Admins {
			return Policy{}, nil, fmt.Errorf("%w: %s: everyone or admins", ErrInvalidInput, name)
		}
		details[name] = string(who)
	}
	for _, l := range in.Limits.all() {
		if l.value < l.least || l.value > l.most {
			return Policy{}, nil, fmt.Errorf("%w: limits.%s: %d to %d", ErrInvalidInput, l.name, l.least, l.most)
		}
		details[l.name] = strconv.Itoa(l.value)
	}
	in.Hidden = append([]string{}, slices.Compact(slices.Sorted(slices.Values(in.Hidden)))...)
	if i := slices.IndexFunc(in.Hidden, func(id string) bool { return !s.ships(id) }); i >= 0 {
		return Policy{}, nil, fmt.Errorf("%w: hidden: no shipped template has the id %q", ErrInvalidInput, in.Hidden[i])
	}
	details["hidden"] = strings.Join(in.Hidden, " ")
	from := in.Version
	in.Version, in.UpdatedBy, in.UpdatedAt = from+1, p.UserID, s.now()
	if err := s.p.Store.SetPolicy(ctx, in, from, ChangedEvent{}); err != nil {
		return Policy{}, nil, err
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.AssistantTemplatePolicyUpdated, Target: "assistant-template-policy", Actor: p.UserID, KeyID: p.KeyID,
		Outcome: audit.OutcomeSuccess, Details: details,
	})
	return in, s.allShipped(), nil
}

// policy is the policy as stored, each limit within this release's ceiling
// and hiding only what this release ships.
func (s *Service) policy(ctx context.Context) (Policy, error) {
	pol, err := s.p.Store.Policy(ctx)
	hidden := []string{}
	for _, id := range pol.Hidden {
		if s.ships(id) {
			hidden = append(hidden, id)
		}
	}
	pol.Hidden = hidden
	l := &pol.Limits
	l.DefinitionBytes, l.Parts, l.Channels = min(l.DefinitionBytes, Ceilings.DefinitionBytes), min(l.Parts, Ceilings.Parts), min(l.Channels, Ceilings.Channels)
	return pol, err
}

func admin(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err == nil && !p.ActsAsAdmin() {
		err = ErrForbidden
	}
	return p, err
}
