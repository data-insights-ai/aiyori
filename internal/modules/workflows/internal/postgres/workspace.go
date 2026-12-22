// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// The workspace workflows (docs/adr/0037-workflows.md, "A label as a
// place"): those a channel's labels bring, their pauses in one channel
// and their resumes, and the menus' event of a label change.

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// Labeled implements workflows.Store.
func (s *Store) Labeled(ctx context.Context, labelIDs []uuid.UUID, channelID uuid.UUID) ([]workflows.Workflow, error) {
	rows, err := s.q(ctx).LabeledWorkflows(ctx, gen.LabeledWorkflowsParams{ChannelID: channelID, LabelIds: nonNil(labelIDs)})
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		w := toWorkflow(gen.WorkflowRow{
			ID: r.ID, Scope: r.Scope, ChannelID: r.ChannelID, OwnerID: r.OwnerID, Name: r.Name, Enabled: r.Enabled,
			Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Definition: r.Definition, AccountID: r.AccountID,
			Autonomy: r.Autonomy, PausedReason: &r.PausedReason, LabelID: r.LabelID,
		})
		if r.PausedHere {
			w.Enabled, w.PausedReason = false, r.PausedReason
			w.Pauses = []workflows.ChannelPause{{ChannelID: channelID, Reason: r.PausedReason, PausedAt: r.PausedAt}}
		}
		out[i] = w
	}
	return out, err
}

// PauseIn implements workflows.Store.
func (s *Store) PauseIn(ctx context.Context, workflowID, channelID uuid.UUID, reason string, at time.Time, ev workflows.Event) (bool, error) {
	paused := false
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		// Under the workflow's lock, which a resume holds too: a resume
		// that committed while the cause was counted is seen, and wins.
		if err := q.LockWorkflowRuns(ctx, workflowID); err != nil {
			return err
		}
		late, err := q.ResumedSince(ctx, gen.ResumedSinceParams{WorkflowID: workflowID, ChannelID: channelID, At: at})
		if errors.Is(err, pgx.ErrNoRows) || late {
			return nil // the workflow went meanwhile, or was resumed since
		}
		if err != nil {
			return err
		}
		n, err := q.PauseInChannel(ctx, gen.PauseInChannelParams{
			WorkflowID: workflowID, ChannelID: channelID, Reason: reason, PausedAt: at,
		})
		if paused = n == 1; err != nil || !paused {
			return err
		}
		return s.inTx(ctx, func(*gen.Queries) error { return nil }, ev)
	})
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23503" {
		return false, nil // the workflow went meanwhile
	}
	return paused, err
}

// Resume implements workflows.Store.
func (s *Store) Resume(ctx context.Context, workflowID uuid.UUID, at time.Time, ev workflows.Event) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.LockWorkflowRuns(ctx, workflowID); err != nil { // as PauseIn
			return err
		}
		channels, err := q.ResumeChannels(ctx, workflowID)
		if err != nil {
			return err
		}
		if err := q.MarkEnabled(ctx, gen.MarkEnabledParams{ID: workflowID, At: at}); err != nil {
			return err
		}
		evs := make([]workflows.Event, len(channels))
		for i, id := range channels {
			evs[i] = ev
			// One commands.changed tells every menu.
			evs[i].ChannelID, evs[i].Commands = id, ev.Commands && i == 0
		}
		return s.inTx(ctx, func(*gen.Queries) error { return nil }, evs...)
	})
}

// PausedIn implements workflows.Store.
func (s *Store) PausedIn(ctx context.Context, workflowID, channelID uuid.UUID) (bool, error) {
	return s.q(ctx).PausedIn(ctx, gen.PausedInParams{WorkflowID: workflowID, ChannelID: channelID})
}

// ResumedIn implements workflows.Store.
func (s *Store) ResumedIn(ctx context.Context, workflowID, channelID uuid.UUID) (time.Time, error) {
	at, err := s.q(ctx).ResumedIn(ctx, gen.ResumedInParams{WorkflowID: workflowID, ChannelID: channelID})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil // never resumed there
	}
	return at, err
}

// ResumeIn implements workflows.Store.
func (s *Store) ResumeIn(ctx context.Context, workflowID, channelID uuid.UUID, at time.Time, ev workflows.Event) (bool, error) {
	resumed := false
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.LockWorkflowRuns(ctx, workflowID); err != nil { // as PauseIn
			return err
		}
		n, err := q.ResumeInChannel(ctx, gen.ResumeInChannelParams{WorkflowID: workflowID, ChannelID: channelID})
		if resumed = n == 1; err != nil || !resumed {
			return err
		}
		if err := q.MarkResumedIn(ctx, gen.MarkResumedInParams{WorkflowID: workflowID, ChannelID: channelID, ResumedAt: at}); err != nil {
			return err
		}
		return s.inTx(ctx, func(*gen.Queries) error { return nil }, ev)
	})
	return resumed && err == nil, err
}

// Pauses implements workflows.Store.
func (s *Store) Pauses(ctx context.Context, workflowIDs []uuid.UUID) (map[uuid.UUID][]workflows.ChannelPause, error) {
	rows, err := s.q(ctx).ChannelPauses(ctx, nonNil(workflowIDs))
	out := make(map[uuid.UUID][]workflows.ChannelPause, len(rows))
	for _, r := range rows {
		out[r.WorkflowID] = append(out[r.WorkflowID], workflows.ChannelPause{ChannelID: r.ChannelID, Reason: r.Reason, PausedAt: r.PausedAt})
	}
	return out, err
}

// LabelsChanged implements workflows.Store.
func (s *Store) LabelsChanged(ctx context.Context) error {
	commands, err := s.q(ctx).WorkspaceCommands(ctx)
	if err != nil || !commands {
		return err
	}
	return s.pool.InTx(ctx, func(ctx context.Context) error { return writeCommandsChanged(ctx, s.events) })
}

// Commanded implements workflows.Store.
func (s *Store) Commanded(ctx context.Context, command string) ([]workflows.Workflow, error) {
	rows, err := s.q(ctx).CommandedWorkflows(ctx, command)
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		out[i] = toWorkflow(gen.WorkflowRow(r))
	}
	return out, err
}

// WorkspaceCommandNames implements workflows.Store.
func (s *Store) WorkspaceCommandNames(ctx context.Context) ([]string, error) {
	return s.q(ctx).WorkspaceCommandNames(ctx)
}

// Everywhere implements workflows.Store.
func (s *Store) Everywhere(ctx context.Context) ([]workflows.Workflow, error) {
	ids, err := s.q(ctx).EverywhereCommands(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]workflows.Workflow, 0, len(ids))
	for _, id := range ids {
		w, err := s.Workflow(ctx, id)
		if errors.Is(err, workflows.ErrNotFound) {
			continue // deleted meanwhile
		}
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}
