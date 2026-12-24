// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package triggers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// countQuiet counts a person's message in channelID for w's quiet
// trigger there. One from before the workflow was last changed, or
// resumed in the channel, counts for nothing, as a schedule's times do
// not that passed while it was off.
func (s *Service) countQuiet(ctx context.Context, w workflows.Workflow, trigger map[string]any, channelID uuid.UUID, m chat.MessageView) error {
	since := w.UpdatedAt
	if w.Workspace() {
		resumed, err := s.p.Store.ResumedIn(ctx, w.ID, channelID)
		if err != nil {
			return err
		}
		if resumed.After(since) {
			since = resumed
		}
	}
	if m.CreatedAt.Before(since) {
		return nil
	}
	in := func(name string, absent int) time.Duration {
		return time.Duration(definition.NumberOr(trigger, name, absent)) * time.Minute
	}
	return s.p.Store.HeardQuiet(ctx, workflows.Quiet{
		WorkflowID: w.ID, ChannelID: channelID, Version: w.Version, LastID: m.ID, LastAt: m.CreatedAt,
		Quiet:       in("quietMinutes", definition.DefaultQuietMinutes),
		MinMessages: definition.NumberOr(trigger, "minMessages", definition.DefaultMinMessages),
		MaxWait:     in("maxWaitMinutes", definition.DefaultMaxWaitMinutes),
	}, since)
}

// fireQuiet starts the runs of the quiet triggers that are due, up to
// maxPerRound, as fireDue does the schedules'.
func (s *Service) fireQuiet(ctx context.Context, now time.Time) error {
	fire := func(w workflows.Workflow, q workflows.Quiet) ([]workflows.Start, error) {
		return s.quietStarts(ctx, w, q)
	}
	var failed []uuid.UUID
	var errs []error
	for range maxPerRound {
		id, started, err := s.p.Store.DueQuiet(ctx, now, failed, fire)
		if err != nil {
			errs = append(errs, fmt.Errorf("quiet trigger of workflow %s: %w", id, err))
			failed = append(failed, id)
		}
		if id == (uuid.UUID{}) {
			break // none is due, or they cannot be read
		}
		for _, r := range started {
			s.runs.RecordStart(ctx, r)
		}
	}
	return errors.Join(errs...)
}

// quietStarts is the run of w that q starts in its place, none while w is
// paused there, its label came off the channel, or nobody can act for it (its first step would find that
// out too, and pause it).
func (s *Service) quietStarts(ctx context.Context, w workflows.Workflow, q workflows.Quiet) ([]workflows.Start, error) {
	in := w.InChannel(q.ChannelID)
	if w.Workspace() {
		if runs, err := s.runsIn(ctx, w, q.ChannelID); err != nil || !runs {
			return nil, err
		}
	} else if _, err := s.runs.Owner(ctx, w); err != nil {
		if runs.Refused(err) {
			return nil, nil
		}
		return nil, err
	}
	pol, err := s.runs.PolicyIn(ctx, in, in.ChannelID)
	if err != nil || w.Personal() && !pol.PersonWorkflows {
		return nil, err
	}
	st := workflows.Started{Trigger: "quiet", TriggerKey: "quiet:" + q.LastID.String(), Data: map[string]string{
		"trigger.message": q.LastID.String(), "trigger.first": q.MessageIDs[0].String(), "trigger.place": q.ChannelID.String(),
	}}
	return []workflows.Start{{Run: s.runs.NewRun(in, st), Limits: pol.Limits.Runs()}}, nil
}

// runsIn reports whether the workspace workflow w runs in the channel now:
// its label is still on it, and it is not paused there.
func (s *Service) runsIn(ctx context.Context, w workflows.Workflow, channelID uuid.UUID) (bool, error) {
	on, err := s.p.Labels.PlaceLabels(ctx, channelID)
	if err != nil || !slices.Contains(on, w.LabelID) {
		return false, err
	}
	paused, err := s.p.Store.PausedIn(ctx, w.ID, channelID)
	return !paused, err
}

// quietTrigger is w's trigger when it is of kind quiet.
func quietTrigger(w workflows.Workflow) (map[string]any, bool) {
	prog, err := engine.Parse(w.Definition)
	if err != nil || prog.TriggerKind() != "quiet" {
		return nil, false
	}
	return prog.Trigger(), true
}
