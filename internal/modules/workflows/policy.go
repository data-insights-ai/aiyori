// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"errors"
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
	// StepsPerDefinition counts nested steps too.
	StepsPerDefinition int
	// BranchesPerParallel holds a parallel step's branches; the kind comes
	// with 0.6.0, until then the policy only keeps the value.
	BranchesPerParallel int
	// MinIntervalMinutes is the shortest interval of a schedule (and of
	// repeat, from 0.6.0). Its ceiling is a floor: no policy goes below.
	MinIntervalMinutes int
	// DataPerRun bounds a run's data in bytes (DataSize): the trigger's
	// values and the steps' results.
	DataPerRun int
}

// DefaultLimits are a policy's until an admin sets one.
var DefaultLimits = Limits{
	WorkflowsPerChannel: 50, RunsPerHour: 120, RunsAtOnce: 10, FailuresBeforePause: 5, RunDepth: 3,
	StepsPerDefinition: 100, BranchesPerParallel: 5, MinIntervalMinutes: 5, DataPerRun: 1 << 20,
}

// DefaultCeilings are the operator's ceilings (WORKFLOWS_MAX_*, and the
// floor WORKFLOWS_MIN_INTERVAL_MINUTES) unless the configuration sets
// others: no policy passes them.
var DefaultCeilings = Limits{
	WorkflowsPerChannel: 200, RunsPerHour: 1000, RunsAtOnce: 50, FailuresBeforePause: 20, RunDepth: 5,
	StepsPerDefinition: 500, BranchesPerParallel: 20, MinIntervalMinutes: 1, DataPerRun: 8 << 20,
}

// The bounds of the definition limits that hold whatever the ceilings
// say: a parallel step has two branches at least, and a run holds at
// least its trigger's ids.
const (
	minBranches   = 2
	minDataPerRun = 1 << 10
)

// Within is l with every limit held to its ceiling, the shortest
// interval to its floor.
func (l Limits) Within(c Limits) Limits {
	return Limits{
		WorkflowsPerChannel: min(l.WorkflowsPerChannel, c.WorkflowsPerChannel),
		RunsPerHour:         min(l.RunsPerHour, c.RunsPerHour),
		RunsAtOnce:          min(l.RunsAtOnce, c.RunsAtOnce),
		FailuresBeforePause: min(l.FailuresBeforePause, c.FailuresBeforePause),
		RunDepth:            min(l.RunDepth, c.RunDepth),
		StepsPerDefinition:  min(l.StepsPerDefinition, c.StepsPerDefinition),
		BranchesPerParallel: min(l.BranchesPerParallel, c.BranchesPerParallel),
		MinIntervalMinutes:  max(l.MinIntervalMinutes, c.MinIntervalMinutes),
		DataPerRun:          min(l.DataPerRun, c.DataPerRun),
	}
}

// maxDataPerRun is the largest data per run a ceiling allows: the
// contract's bound, and far below what a run's row holds.
const maxDataPerRun = 1 << 30

// CheckCeilings reports operator ceilings c that the release cannot keep:
// more steps than a definition holds, a floor of more than a day, fewer
// than two branches or more data per run than maxDataPerRun.
func (c Limits) CheckCeilings() error {
	var errs []error
	if c.StepsPerDefinition > definition.MaxSteps {
		errs = append(errs, fmt.Errorf("WORKFLOWS_MAX_STEPS must be at most %d", definition.MaxSteps))
	}
	if c.BranchesPerParallel < minBranches {
		errs = append(errs, fmt.Errorf("WORKFLOWS_MAX_BRANCHES must be at least %d", minBranches))
	}
	if c.MinIntervalMinutes > definition.MaxIntervalMinutes {
		errs = append(errs, fmt.Errorf("WORKFLOWS_MIN_INTERVAL_MINUTES must be at most %d", definition.MaxIntervalMinutes))
	}
	if c.DataPerRun < minDataPerRun || c.DataPerRun > maxDataPerRun {
		errs = append(errs, fmt.Errorf("WORKFLOWS_MAX_DATA_PER_RUN must be %d to %d bytes", minDataPerRun, maxDataPerRun))
	}
	return errors.Join(errs...)
}

// orStored is l with each definition limit it leaves out (0: a client of
// the release before, which knows none of them) as stored holds it.
func (l Limits) orStored(stored Limits) Limits {
	for _, f := range []struct{ v, s *int }{
		{&l.StepsPerDefinition, &stored.StepsPerDefinition}, {&l.BranchesPerParallel, &stored.BranchesPerParallel},
		{&l.MinIntervalMinutes, &stored.MinIntervalMinutes}, {&l.DataPerRun, &stored.DataPerRun},
	} {
		if *f.v == 0 {
			*f.v = *f.s
		}
	}
	return l
}

// DataSize is the bytes of a run's data as DataPerRun counts them: its
// names and values.
func DataSize(data map[string]string) int {
	n := 0
	for k, v := range data {
		n += len(k) + len(v)
	}
	return n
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
		{"stepsPerDefinition", p.Limits.StepsPerDefinition, 1, c.StepsPerDefinition},
		{"branchesPerParallel", p.Limits.BranchesPerParallel, minBranches, c.BranchesPerParallel},
		{"minIntervalMinutes", p.Limits.MinIntervalMinutes, c.MinIntervalMinutes, definition.MaxIntervalMinutes},
		{"dataPerRun", p.Limits.DataPerRun, minDataPerRun, c.DataPerRun},
	} {
		if l.v < l.lo || l.v > l.max {
			bound := "ceiling"
			if l.name == "minIntervalMinutes" {
				bound = "floor"
			}
			out = append(out, Problem{Path: "/limits/" + l.name, Message: fmt.Sprintf("%d to %d, the operator's %s", l.lo, l.max, bound)})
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
	stored, err := s.p.Store.Policy(ctx)
	if err != nil {
		return Policy{}, err
	}
	in.Limits = in.Limits.orStored(stored.Limits)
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
			"runDepth": strconv.Itoa(in.Limits.RunDepth), "stepsPerDefinition": strconv.Itoa(in.Limits.StepsPerDefinition),
			"branchesPerParallel": strconv.Itoa(in.Limits.BranchesPerParallel), "minIntervalMinutes": strconv.Itoa(in.Limits.MinIntervalMinutes),
			"dataPerRun": strconv.Itoa(in.Limits.DataPerRun), "retentionDays": strconv.Itoa(in.RetentionDays),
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

// notAllowed lists what of a definition pol does not allow: a step of a
// kind it leaves out, more steps than it holds, a schedule that fires
// more often than its shortest interval.
func notAllowed(pol Policy, checked definition.Checked) []Problem {
	var out []Problem
	if checked.Steps > pol.Limits.StepsPerDefinition {
		out = append(out, Problem{Path: "/definition/steps",
			Message: fmt.Sprintf("at most %d steps, nested ones included, as the workspace's policy allows", pol.Limits.StepsPerDefinition)})
	}
	if iv := checked.Interval; iv.Path != "" && iv.Minutes < pol.Limits.MinIntervalMinutes {
		out = append(out, Problem{Path: "/definition" + iv.Path,
			Message: fmt.Sprintf("at least %d minutes apart, as the workspace's policy allows", pol.Limits.MinIntervalMinutes)})
	}
	for _, k := range checked.StepKinds {
		if !pol.Allows(k.Kind) {
			out = append(out, Problem{Path: "/definition" + k.Path, Message: "a step kind the workspace's policy allows"})
		}
	}
	return out
}
