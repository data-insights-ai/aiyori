// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// What the triggers quiet and form keep between events.

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// HeardQuiet implements workflows.ActivityStore.
func (s *Store) HeardQuiet(ctx context.Context, q workflows.Quiet, since time.Time) error {
	return s.q(ctx).HeardQuiet(ctx, gen.HeardQuietParams{
		WorkflowID: q.WorkflowID, ChannelID: q.ChannelID, Version: safecast.IntToInt32(q.Version), MessageID: q.LastID, At: q.LastAt, Since: since,
		QuietMinutes: minutes(q.Quiet), MinMessages: safecast.IntToInt32(q.MinMessages), MaxWaitMinutes: minutes(q.MaxWait),
	})
}

func minutes(d time.Duration) int32 { return safecast.IntToInt32(int(d / time.Minute)) }

// DueQuiet implements workflows.ActivityStore. Like DueSchedule it takes
// a candidate's workflow lock before its row and reads it again under
// both: another round that fired it meanwhile left nothing due.
func (s *Store) DueQuiet(ctx context.Context, now time.Time, skip []uuid.UUID, fire workflows.FireQuiet) (uuid.UUID, []workflows.Run, error) {
	due, err := s.q(ctx).DueQuiets(ctx, gen.DueQuietsParams{Now: now, Skip: nonNil(skip), MaxQuiets: dueCandidates})
	if err != nil {
		return uuid.UUID{}, nil, err
	}
	for _, d := range due {
		claimed, started, err := s.dueQuiet(ctx, gen.DueQuietParams{WorkflowID: d.WorkflowID, ChannelID: d.ChannelID, Now: now}, fire)
		if err != nil || claimed {
			return d.WorkflowID, started, err
		}
	}
	return uuid.UUID{}, nil, nil
}

func (s *Store) dueQuiet(ctx context.Context, at gen.DueQuietParams, fire workflows.FireQuiet) (bool, []workflows.Run, error) {
	claimed := false
	var started []workflows.Run
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.LockWorkflowRuns(ctx, at.WorkflowID); err != nil {
			return err
		}
		row, err := q.DueQuiet(ctx, at)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		claimed = true
		if err := q.FiredQuiet(ctx, gen.FiredQuietParams{WorkflowID: row.WorkflowID, ChannelID: row.ChannelID}); err != nil {
			return err
		}
		w, err := s.Workflow(ctx, row.WorkflowID)
		if errors.Is(err, workflows.ErrNotFound) {
			return nil
		}
		if err != nil || !w.Acts() || w.Version != int(row.Version) {
			return err
		}
		starts, err := fire(w, toQuiet(row))
		if err != nil {
			return err
		}
		started, err = s.insertStarts(ctx, q, starts)
		return err
	})
	return claimed, started, err
}

func toQuiet(r gen.WorkflowsQuiet) workflows.Quiet {
	return workflows.Quiet{
		WorkflowID: r.WorkflowID, ChannelID: r.ChannelID, Version: int(r.Version), MessageIDs: r.MessageIds, FirstAt: r.FirstAt,
		LastID: r.LastID, LastAt: r.LastAt, Quiet: time.Duration(r.QuietMinutes) * time.Minute, MinMessages: int(r.MinMessages),
		MaxWait: time.Duration(r.MaxWaitMinutes) * time.Minute,
	}
}

// OpenForm implements workflows.ActivityStore.
func (s *Store) OpenForm(ctx context.Context, f workflows.Form) (workflows.Form, error) {
	r, err := s.q(ctx).OpenForm(ctx, gen.OpenFormParams{
		WorkflowID: f.WorkflowID, ChannelID: f.ChannelID, Version: safecast.IntToInt32(f.Version), MessageID: f.MessageID, CreatedAt: f.CreatedAt,
	})
	return toForm(r), err
}

// FormPosted implements workflows.ActivityStore.
func (s *Store) FormPosted(ctx context.Context, messageID, posterID uuid.UUID) error {
	return s.q(ctx).FormPosted(ctx, gen.FormPostedParams{MessageID: messageID, PosterID: nullable(posterID)})
}

// Forms implements workflows.ActivityStore.
func (s *Store) Forms(ctx context.Context, after uuid.UUID, limit int) ([]workflows.Form, error) {
	rows, err := s.q(ctx).Forms(ctx, gen.FormsParams{After: after, MaxForms: safecast.IntToInt32(limit)})
	out := make([]workflows.Form, len(rows))
	for i, r := range rows {
		out[i] = toForm(r)
	}
	return out, err
}

// FormOf implements workflows.ActivityStore.
func (s *Store) FormOf(ctx context.Context, messageID uuid.UUID) (workflows.Form, error) {
	r, err := s.q(ctx).FormOf(ctx, messageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Form{}, workflows.ErrNotFound
	}
	return toForm(r), err
}

// DeleteForm implements workflows.ActivityStore.
func (s *Store) DeleteForm(ctx context.Context, messageID uuid.UUID) error {
	return s.q(ctx).DeleteForm(ctx, messageID)
}

func toForm(r gen.WorkflowsForm) workflows.Form {
	return workflows.Form{
		WorkflowID: r.WorkflowID, ChannelID: r.ChannelID, Version: int(r.Version), MessageID: r.MessageID, PosterID: orZero(r.PosterID),
		CreatedAt: r.CreatedAt,
	}
}
