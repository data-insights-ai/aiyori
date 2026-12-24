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

	"github.com/bds421/rho-kit/core/v2/redact"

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

// Limits bound the workflows and their runs (docs/explanation/workflows.md, "Limits").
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
	// BranchesPerParallel holds a parallel step's branches.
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
	for _, f := range limitFields {
		f.narrow(f.of(&l), *f.of(&c))
	}
	return l
}

// maxDataPerRun is the largest data per run a ceiling allows: the
// contract's bound, and far below what a run's row holds.
const maxDataPerRun = 1 << 30

// CheckCeilings reports operator ceilings c that the release cannot keep:
// more steps than a definition holds, a floor of more than a day, fewer
// than two branches or more than a parallel step holds, or more data per
// run than maxDataPerRun.
func (c Limits) CheckCeilings() error {
	var errs []error
	if c.StepsPerDefinition > definition.MaxSteps {
		errs = append(errs, redact.Safef("WORKFLOWS_MAX_STEPS must be at most %d", definition.MaxSteps))
	}
	if c.BranchesPerParallel < minBranches || c.BranchesPerParallel > definition.MaxBranches {
		errs = append(errs, redact.Safef("WORKFLOWS_MAX_BRANCHES must be %d to %d", minBranches, definition.MaxBranches))
	}
	if c.MinIntervalMinutes > definition.MaxIntervalMinutes {
		errs = append(errs, redact.Safef("WORKFLOWS_MIN_INTERVAL_MINUTES must be at most %d", definition.MaxIntervalMinutes))
	}
	if c.DataPerRun < minDataPerRun || c.DataPerRun > maxDataPerRun {
		errs = append(errs, redact.Safef("WORKFLOWS_MAX_DATA_PER_RUN must be %d to %d bytes", minDataPerRun, maxDataPerRun))
	}
	return errors.Join(errs...)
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

// Policy is the workspace's policy for workflows (docs/explanation/workflows.md, "Who
// creates, sees and runs"): the default narrows nothing.
type Policy struct {
	// Version counts the changes; 0 is the default, which no admin set.
	Version  int
	Creators Creators
	// StepKinds are the step kinds workflows may use; nil, every kind.
	StepKinds []string
	Limits    Limits
	// PersonWorkflows lets every person keep workflows of their own (scope
	// person); off, none is created, changed into a new version, enabled
	// or run, and the ones there stay for their persons to read and delete.
	PersonWorkflows bool
	// WorkflowsPerPerson is how many workflows of their own a person keeps.
	WorkflowsPerPerson int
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
	return Policy{Creators: CreatorsManagers, Limits: DefaultLimits, PersonWorkflows: true, WorkflowsPerPerson: DefaultWorkflowsPerPerson}
}

// DefaultWorkflowsPerPerson and MaxWorkflowsPerPerson bound the workflows
// of a person's own: the default, and the most a policy allows.
const (
	DefaultWorkflowsPerPerson = 50
	MaxWorkflowsPerPerson     = 1000
)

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
		out = append(out, problem("/creators", definition.CodeCreators, nil))
	}
	_, steps := definition.Catalog()
	for i, k := range p.StepKinds {
		if !slices.ContainsFunc(steps, func(s definition.Schema) bool { return s.Kind == k }) {
			out = append(out, problem("/stepKinds/"+strconv.Itoa(i), definition.CodeStepKind, nil))
		}
	}
	for _, l := range limitFields {
		v, lo, hi := *l.of(&p.Limits), *l.of(&lowestLimits), *l.of(&c)
		bound := definition.CodeLimitCeiling
		if l.floor {
			lo, hi, bound = hi, definition.MaxIntervalMinutes, definition.CodeLimitFloor
		}
		if v < lo || v > hi {
			out = append(out, problem("/limits/"+l.name, bound, definition.Params{"min": lo, "max": hi}))
		}
	}
	if p.WorkflowsPerPerson < 1 || p.WorkflowsPerPerson > MaxWorkflowsPerPerson {
		out = append(out, problem("/workflowsPerPerson", definition.CodeLimitCeiling, definition.Params{"min": 1, "max": MaxWorkflowsPerPerson}))
	}
	if p.RetentionDays < 0 || p.RetentionDays > MaxRetentionDays {
		out = append(out, problem("/retentionDays", definition.CodeRetention, definition.Params{"max": MaxRetentionDays}))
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
	details := map[string]string{
		"version": strconv.Itoa(in.Version), "creators": string(in.Creators), "stepKinds": kinds, "retentionDays": strconv.Itoa(in.RetentionDays),
		"personWorkflows": strconv.FormatBool(in.PersonWorkflows), "workflowsPerPerson": strconv.Itoa(in.WorkflowsPerPerson),
	}
	for _, l := range limitFields {
		details[l.name] = strconv.Itoa(*l.of(&in.Limits))
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowPolicyUpdated, Target: "workflow-policy", Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: details,
	})
	return in, nil
}

// mayWrite is the policy as it applies in a channel, once it lets p
// create, write a version or enable a workflow there, which makes them
// its owner.
func (s *Service) mayWrite(ctx context.Context, p identity.Principal, channelID uuid.UUID) (Policy, error) {
	pol, err := s.ForChannel(ctx, channelID)
	if err != nil {
		return Policy{}, err
	}
	if pol.Creators == CreatorsAdmins && !p.ActsAsAdmin() {
		return Policy{}, fmt.Errorf("%w: the workspace's policy lets admins alone create, change and enable workflows", ErrForbidden)
	}
	return pol, nil
}

// CheckDefinition checks a definition alone, against the catalog and the
// workspace's policy: a template's workflow part, checked before anyone
// applies it to a channel (docs/explanation/templates.md), so its places, people and
// assistants are examples. The problems' paths start at /definition.
func (s *Service) CheckDefinition(ctx context.Context, raw []byte) ([]Problem, error) {
	pol, err := s.Effective(ctx)
	if err != nil {
		return nil, err
	}
	checked := definition.Check(raw)
	return append(under("/definition", checked.Problems), notAllowed(pol, checked)...), nil
}

// notAllowed lists what of a definition pol does not allow: a step of a
// kind it leaves out, more steps than it holds, a parallel step of more
// branches, a schedule that fires more often than its shortest interval.
func notAllowed(pol Policy, checked definition.Checked) []Problem {
	var out []Problem
	if checked.Steps > pol.Limits.StepsPerDefinition {
		out = append(out, problem("/definition/steps", definition.CodePolicySteps, definition.Params{"max": pol.Limits.StepsPerDefinition}))
	}
	for _, b := range checked.Branches {
		if b.Count > pol.Limits.BranchesPerParallel {
			out = append(out, problem("/definition"+b.Path, definition.CodePolicyBranches, definition.Params{"max": pol.Limits.BranchesPerParallel}))
		}
	}
	for _, iv := range checked.Intervals {
		if iv.Minutes < pol.Limits.MinIntervalMinutes {
			out = append(out, problem("/definition"+iv.Path, definition.CodePolicyInterval, definition.Params{"min": pol.Limits.MinIntervalMinutes}))
		}
	}
	for _, k := range checked.StepKinds {
		if !pol.Allows(k.Kind) {
			out = append(out, problem("/definition"+k.Path, definition.CodeStepNotAllowed, nil))
		}
	}
	return out
}

// copyRuns bounds a copy's runs per hour and at once in no way its
// source was: an incoming webhook's posts are bounded before its
// workflow (60 a minute, as in 0.4.9), an outgoing webhook's and a
// command's never were.
const copyRuns = 1 << 30

// copyDataPerRun is the least data a copy's run holds: an incoming
// webhook took 256 KiB bodies in 0.4.9, kept as text with its values.
const copyDataPerRun = 1 << 20

// CopiedLimits are l as they apply to a workflow the upgrade copied from
// an integration, an event rule or a recurring task (Workflow.CopyLimits,
// ADR 0037: nothing outside notices): no runs per hour or at once and
// no pause after failures (FailuresBeforePause 0), which its source had
// not, and data per run enough for what its source took.
func CopiedLimits(l Limits) Limits {
	l.RunsPerHour, l.RunsAtOnce, l.FailuresBeforePause = copyRuns, copyRuns, 0
	l.DataPerRun = max(l.DataPerRun, copyDataPerRun)
	return l
}
