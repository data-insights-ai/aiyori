// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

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
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// Creators is who may create a channel's workflow, write a version of
// one or enable it: whoever then owns it.
type Creators string

const (
	// CreatorsManagers are the channel's owners and the workspace's admins.
	CreatorsManagers Creators = "managers"
	// CreatorsAdmins are the workspace's admins alone.
	CreatorsAdmins Creators = "admins"
)

// Limits bound the workflows and their runs (ADR 0037, "Limits").
type Limits struct {
	WorkflowsPerChannel int
	RunsPerHour         int
	RunsAtOnce          int
	FailuresBeforePause int
	// RunDepth is how deep what runs cause may go: a run a run caused is
	// one deeper, and past it nothing fires.
	RunDepth int
}

// DefaultLimits are a policy's until an admin sets one.
var DefaultLimits = Limits{
	WorkflowsPerChannel: 50, RunsPerHour: 120, RunsAtOnce: 10, FailuresBeforePause: 5, RunDepth: 3,
}

// DefaultCeilings are the operator's ceilings (WORKFLOWS_MAX_*) unless
// the configuration sets others: no policy passes them.
var DefaultCeilings = Limits{
	WorkflowsPerChannel: 200, RunsPerHour: 1000, RunsAtOnce: 50, FailuresBeforePause: 20, RunDepth: 5,
}

// Within is l with every limit held to its ceiling.
func (l Limits) Within(c Limits) Limits {
	return Limits{
		WorkflowsPerChannel: min(l.WorkflowsPerChannel, c.WorkflowsPerChannel),
		RunsPerHour:         min(l.RunsPerHour, c.RunsPerHour),
		RunsAtOnce:          min(l.RunsAtOnce, c.RunsAtOnce),
		FailuresBeforePause: min(l.FailuresBeforePause, c.FailuresBeforePause),
		RunDepth:            min(l.RunDepth, c.RunDepth),
	}
}

// Runs are the limits a new run is held to.
func (l Limits) Runs() RunLimits { return RunLimits{PerHour: l.RunsPerHour, AtOnce: l.RunsAtOnce} }

// Allowance is what a policy allows whoever writes a workflow: who may
// create, write and enable one, the step kinds (nil, every kind) and the
// limits, as they apply.
type Allowance struct {
	Creators  Creators
	StepKinds []string
	Limits    Limits
}

// Policy is the workspace's policy for workflows (ADR 0037, "Who
// creates, sees and runs"): the default narrows nothing.
type Policy struct {
	// Version counts the changes; 0 is the default, which no admin set.
	Version  int
	Creators Creators
	// StepKinds are the step kinds workflows may use; nil, every kind.
	StepKinds []string
	Limits    Limits
	// RetentionDays is how long a run's data is kept after the run ended,
	// when shorter than its channel's retention; 0 leaves the channel's.
	RetentionDays int
	// UpdatedBy is the admin who set it; zero for the default or once
	// they were erased.
	UpdatedBy uuid.UUID
	UpdatedAt time.Time
}

// DefaultPolicy holds until an admin sets one.
func DefaultPolicy() Policy {
	return Policy{Creators: CreatorsManagers, Limits: DefaultLimits}
}

// MaxRetentionDays is the longest retention a policy names.
const MaxRetentionDays = 36500

// Allows reports whether the policy lets workflows use the step kind.
func (p Policy) Allows(kind string) bool {
	return p.StepKinds == nil || slices.Contains(p.StepKinds, kind)
}

// RetainedBefore is when a run must have ended for its data to go by the
// policy's own period, at now; zero when the policy sets none.
func (p Policy) RetainedBefore(now time.Time) time.Time {
	if p.RetentionDays == 0 {
		return time.Time{}
	}
	return now.AddDate(0, 0, -p.RetentionDays)
}

// check lists what is wrong with p, a policy an admin sets, against the
// ceilings and the catalog's step kinds.
func (p Policy) check(c Limits) []Problem {
	var out []Problem
	if p.Creators != CreatorsManagers && p.Creators != CreatorsAdmins {
		out = append(out, Problem{Path: "/creators", Message: "managers or admins"})
	}
	_, steps := definition.Catalog()
	for i, k := range p.StepKinds {
		if !slices.ContainsFunc(steps, func(s definition.Schema) bool { return s.Kind == k }) {
			out = append(out, Problem{Path: "/stepKinds/" + strconv.Itoa(i), Message: "a step kind of listWorkflowKinds"})
		}
	}
	for _, l := range []struct {
		name       string
		v, lo, max int
	}{
		{"workflowsPerChannel", p.Limits.WorkflowsPerChannel, 1, c.WorkflowsPerChannel},
		{"runsPerHour", p.Limits.RunsPerHour, 1, c.RunsPerHour},
		{"runsAtOnce", p.Limits.RunsAtOnce, 1, c.RunsAtOnce},
		{"failuresBeforePause", p.Limits.FailuresBeforePause, 1, c.FailuresBeforePause},
		{"runDepth", p.Limits.RunDepth, 0, c.RunDepth},
	} {
		if l.v < l.lo || l.v > l.max {
			out = append(out, Problem{Path: "/limits/" + l.name, Message: fmt.Sprintf("%d to %d, the operator's ceiling", l.lo, l.max)})
		}
	}
	if p.RetentionDays < 0 || p.RetentionDays > MaxRetentionDays {
		out = append(out, Problem{Path: "/retentionDays", Message: fmt.Sprintf("0 to %d", MaxRetentionDays)})
	}
	return out
}

// Ceilings are the operator's ceilings on every limit.
func (s *Service) Ceilings() Limits { return s.p.Ceilings }

// Policy is the workspace's policy as stored, for admins alone (ADR
// 0037): whoever writes a workflow reads what applies in Validate's
// Allowed, without who set it or the ceilings.
func (s *Service) Policy(ctx context.Context) (Policy, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Policy{}, err
	}
	if !p.ActsAsAdmin() {
		return Policy{}, ErrForbidden
	}
	return s.p.Store.Policy(ctx)
}

// Effective is the policy as it applies, with every limit held to the
// operator's ceiling, checking no caller: the runs and the sweep read it.
func (s *Service) Effective(ctx context.Context) (Policy, error) {
	p, err := s.p.Store.Policy(ctx)
	p.Limits = p.Limits.Within(s.p.Ceilings)
	return p, err
}

// SetPolicy replaces the policy at in.Version; admins alone.
func (s *Service) SetPolicy(ctx context.Context, in Policy) (Policy, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Policy{}, err
	}
	if !p.ActsAsAdmin() {
		return Policy{}, ErrForbidden
	}
	if problems := in.check(s.p.Ceilings); len(problems) > 0 {
		return Policy{}, &Invalid{Problems: problems}
	}
	from := in.Version
	in.Version, in.UpdatedBy, in.UpdatedAt = from+1, p.UserID, s.p.Now()
	if err := s.p.Store.SetPolicy(ctx, in, from); err != nil {
		return Policy{}, err
	}
	kinds := "all"
	if in.StepKinds != nil {
		kinds = strings.Join(in.StepKinds, ",")
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowPolicyUpdated, Target: "workflow-policy", Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{
			"version": strconv.Itoa(in.Version), "creators": string(in.Creators), "stepKinds": kinds,
			"workflowsPerChannel": strconv.Itoa(in.Limits.WorkflowsPerChannel), "runsPerHour": strconv.Itoa(in.Limits.RunsPerHour),
			"runsAtOnce": strconv.Itoa(in.Limits.RunsAtOnce), "failuresBeforePause": strconv.Itoa(in.Limits.FailuresBeforePause),
			"runDepth": strconv.Itoa(in.Limits.RunDepth), "retentionDays": strconv.Itoa(in.RetentionDays),
		},
	})
	return in, nil
}

// mayWrite is the policy as it applies, once it lets p create, write a
// version or enable a workflow, which makes them its owner.
func (s *Service) mayWrite(ctx context.Context, p identity.Principal) (Policy, error) {
	pol, err := s.Effective(ctx)
	if err != nil {
		return Policy{}, err
	}
	if pol.Creators == CreatorsAdmins && !p.ActsAsAdmin() {
		return Policy{}, fmt.Errorf("%w: the workspace's policy lets admins alone create, change and enable workflows", ErrForbidden)
	}
	return pol, nil
}

// notAllowed lists the steps of a kind pol does not allow.
func notAllowed(pol Policy, checked definition.Checked) []Problem {
	var out []Problem
	for _, k := range checked.StepKinds {
		if !pol.Allows(k.Kind) {
			out = append(out, Problem{Path: "/definition" + k.Path, Message: "a step kind the workspace's policy allows"})
		}
	}
	return out
}
