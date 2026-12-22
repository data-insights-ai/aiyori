// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// limitField is one limit: its name in the API, where Limits and
// ChannelValues keep it, and whether it is a floor (the shortest
// interval), where a stricter value is a larger one.
type limitField struct {
	name  string
	of    func(*Limits) *int
	own   func(*ChannelValues) **int
	floor bool
}

// narrow sets *v to the stricter of *v and bound: the smaller, the
// larger for a floor.
func (f limitField) narrow(v *int, bound int) {
	if f.floor {
		*v = max(*v, bound)
	} else {
		*v = min(*v, bound)
	}
}

// limitFields are every limit, in the order of the contract.
var limitFields = []limitField{
	{"workflowsPerChannel", func(l *Limits) *int { return &l.WorkflowsPerChannel }, func(c *ChannelValues) **int { return &c.WorkflowsPerChannel }, false},
	{"runsPerHour", func(l *Limits) *int { return &l.RunsPerHour }, func(c *ChannelValues) **int { return &c.RunsPerHour }, false},
	{"runsAtOnce", func(l *Limits) *int { return &l.RunsAtOnce }, func(c *ChannelValues) **int { return &c.RunsAtOnce }, false},
	{"failuresBeforePause", func(l *Limits) *int { return &l.FailuresBeforePause }, func(c *ChannelValues) **int { return &c.FailuresBeforePause }, false},
	{"runDepth", func(l *Limits) *int { return &l.RunDepth }, func(c *ChannelValues) **int { return &c.RunDepth }, false},
	{"stepsPerDefinition", func(l *Limits) *int { return &l.StepsPerDefinition }, func(c *ChannelValues) **int { return &c.StepsPerDefinition }, false},
	{"branchesPerParallel", func(l *Limits) *int { return &l.BranchesPerParallel }, func(c *ChannelValues) **int { return &c.BranchesPerParallel }, false},
	{"minIntervalMinutes", func(l *Limits) *int { return &l.MinIntervalMinutes }, func(c *ChannelValues) **int { return &c.MinIntervalMinutes }, true},
	{"dataPerRun", func(l *Limits) *int { return &l.DataPerRun }, func(c *ChannelValues) **int { return &c.DataPerRun }, false},
}

// lowestLimits are the smallest values a policy or a channel sets; the
// shortest interval's is the operator's floor instead.
var lowestLimits = Limits{
	WorkflowsPerChannel: 1, RunsPerHour: 1, RunsAtOnce: 1, FailuresBeforePause: 1, RunDepth: 0,
	StepsPerDefinition: 1, BranchesPerParallel: minBranches, MinIntervalMinutes: 1, DataPerRun: minDataPerRun,
}

// ChannelValues are a channel's own limits (docs/explanation/workflows.md, "Limits"); nil
// follows the workspace's.
type ChannelValues struct {
	WorkflowsPerChannel *int
	RunsPerHour         *int
	RunsAtOnce          *int
	FailuresBeforePause *int
	RunDepth            *int
	StepsPerDefinition  *int
	BranchesPerParallel *int
	MinIntervalMinutes  *int
	DataPerRun          *int
}

// ChannelLimits are what a channel's owners set for their channel's
// workflows, within the workspace's policy.
type ChannelLimits struct {
	ChannelID uuid.UUID
	// Version counts the changes; 0 while the owners set none.
	Version int
	Values  ChannelValues
	// RetentionDays is how long a run's data is kept after the run ended;
	// 0 follows the workspace's.
	RetentionDays int
	// UpdatedBy is who set them; zero until then or once they were erased.
	UpdatedBy uuid.UUID
	UpdatedAt time.Time
}

// ChannelLimitsView is a channel's limits as its members read them, with
// the workspace's they are held within.
type ChannelLimitsView struct {
	ChannelLimits
	// Workspace are the workspace's limits as they apply; WorkspaceRetentionDays
	// its period for run data, 0 for none.
	Workspace              Limits
	WorkspaceRetentionDays int
	// Effective are the limits the channel's workflows are held to.
	Effective  Limits
	Manageable bool
}

// For is l narrowed by a channel's own values: each the stricter of
// the two, so a workspace value lowered below a channel's holds at once.
func (l Limits) For(c ChannelValues) Limits {
	for _, f := range limitFields {
		if own := *f.own(&c); own != nil {
			f.narrow(f.of(&l), *own)
		}
	}
	return l
}

// shorterDays is the shorter of two periods in days, where 0 is none.
func shorterDays(a, b int) int {
	if a == 0 || (b != 0 && b < a) {
		return b
	}
	return a
}

// check lists what of c lies outside the workspace's policy ws as it
// applies: a limit above the workspace's (a shortest interval below it)
// or a retention longer than its period for workflows.
func (c ChannelLimits) check(ws Policy) []Problem {
	var out []Problem
	for _, f := range limitFields {
		own := *f.own(&c.Values)
		if own == nil {
			continue
		}
		lo, hi := *f.of(&lowestLimits), *f.of(&ws.Limits)
		if f.floor {
			lo, hi = hi, definition.MaxIntervalMinutes
		}
		if *own < lo || *own > hi {
			out = append(out, problem("/limits/"+f.name, definition.CodeLimitWorkspace, definition.Params{"min": lo, "max": hi}))
		}
	}
	most := MaxRetentionDays
	if ws.RetentionDays > 0 {
		most = ws.RetentionDays
	}
	if c.RetentionDays < 0 || c.RetentionDays > most {
		out = append(out, problem("/retentionDays", definition.CodeRetentionWithin, definition.Params{"max": most}))
	}
	return out
}

// ForChannel is the policy as it applies in a channel, checking no
// caller: the workspace's, with each limit narrowed by the channel's own
// and the shorter of the two periods for run data.
func (s *Service) ForChannel(ctx context.Context, channelID uuid.UUID) (Policy, error) {
	pol, err := s.Effective(ctx)
	if err != nil {
		return Policy{}, err
	}
	own, err := s.p.Store.ChannelLimits(ctx, channelID)
	if err != nil {
		return Policy{}, err
	}
	pol.Limits = pol.Limits.For(own.Values)
	pol.RetentionDays = shorterDays(pol.RetentionDays, own.RetentionDays)
	return pol, nil
}

// ChannelLimits is a channel's own limits for whoever reads the channel.
func (s *Service) ChannelLimits(ctx context.Context, channelID uuid.UUID) (ChannelLimitsView, error) {
	p, c, err := s.reader(ctx, channelID)
	if err != nil {
		return ChannelLimitsView{}, err
	}
	own, err := s.p.Store.ChannelLimits(ctx, channelID)
	if err != nil {
		return ChannelLimitsView{}, err
	}
	return s.view(ctx, own, manager(p, c) == nil && !c.Archived())
}

// view is own with the workspace's limits as they apply now.
func (s *Service) view(ctx context.Context, own ChannelLimits, manageable bool) (ChannelLimitsView, error) {
	ws, err := s.Effective(ctx)
	if err != nil {
		return ChannelLimitsView{}, err
	}
	return ChannelLimitsView{
		ChannelLimits: own, Workspace: ws.Limits, WorkspaceRetentionDays: ws.RetentionDays,
		Effective: ws.Limits.For(own.Values), Manageable: manageable,
	}, nil
}

// SetChannelLimits replaces a channel's own limits at in.Version, for its
// owners and admins; each within the workspace's as it applies now. An
// archived channel is read-only: chat's ErrArchived, as a conflict.
func (s *Service) SetChannelLimits(ctx context.Context, in ChannelLimits) (ChannelLimitsView, error) {
	p, c, err := s.reader(ctx, in.ChannelID)
	if err != nil {
		return ChannelLimitsView{}, err
	}
	if err := manager(p, c); err != nil {
		return ChannelLimitsView{}, err
	}
	if c.Archived() {
		return ChannelLimitsView{}, fmt.Errorf("%w: %w", ErrConflict, chat.ErrArchived)
	}
	ws, err := s.Effective(ctx)
	if err != nil {
		return ChannelLimitsView{}, err
	}
	if problems := in.check(ws); len(problems) > 0 {
		return ChannelLimitsView{}, &Invalid{Problems: problems}
	}
	from := in.Version
	in.Version, in.UpdatedBy, in.UpdatedAt = from+1, p.UserID, s.p.Now()
	if err := s.p.Store.SetChannelLimits(ctx, in, from, Event{ChannelID: in.ChannelID}); err != nil {
		return ChannelLimitsView{}, err
	}
	details := map[string]string{"version": strconv.Itoa(in.Version), "retentionDays": strconv.Itoa(in.RetentionDays)}
	for _, f := range limitFields {
		if own := *f.own(&in.Values); own != nil {
			details[f.name] = strconv.Itoa(*own)
		}
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowLimitsUpdated, Target: "channels/" + in.ChannelID.String(), Actor: p.UserID, KeyID: p.KeyID,
		Outcome: audit.OutcomeSuccess, Details: details,
	})
	return s.view(ctx, in, true)
}

// busiestWorkflows is how many workflows RunUse names.
const busiestWorkflows = 10

// RunUse is what one workflow used in one channel of the limits on its
// runs: those it started in the hour before now (runsPerHour) and those
// not ended (runsAtOnce).
type RunUse struct {
	WorkflowID, ChannelID uuid.UUID
	Name                  string
	LastHour, Open        int
}

// RunUse is the workflows with the most runs started in the last hour,
// most first, for an admin beside the policy's limits.
func (s *Service) RunUse(ctx context.Context) ([]RunUse, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if !p.ActsAsAdmin() {
		return nil, ErrForbidden
	}
	return s.p.Store.BusiestWorkflows(ctx, s.p.Now().Add(-time.Hour), busiestWorkflows)
}
