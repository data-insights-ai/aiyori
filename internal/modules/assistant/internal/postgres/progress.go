// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

// unrecorded is what the usage column holds: what the run's row does not
// yet, and what paid it.
type unrecorded struct {
	runs.Usage
	Paid paid `json:"paid,omitzero"`
}

// paid is a runs.Charge without its Secret.
type paid struct {
	Payer    runs.Payer    `json:"payer"`
	KeyID    uuid.UUID     `json:"keyId"`
	KeyScope runs.KeyScope `json:"keyScope"`
	PersonID uuid.UUID     `json:"personId"`
	At       time.Time     `json:"at"`
}

// KeepProgress implements progress.Store.
func (s *Store) KeepProgress(ctx context.Context, p progress.Kept) error {
	turns, err := json.Marshal(p.Turns)
	if err != nil {
		return fmt.Errorf("encode the turns: %w", err)
	}
	c := p.Paid
	usage, err := json.Marshal(unrecorded{p.Usage, paid{c.Payer, c.KeyID, c.KeyScope, c.PersonID, c.At}})
	if err != nil {
		return fmt.Errorf("encode the usage: %w", err)
	}
	return s.q(ctx).KeepProgress(ctx, gen.KeepProgressParams{
		ReplyID: p.RunID, RequestedBy: p.RequestedBy, ConfirmationID: nullable(p.Confirmation),
		Turns: turns, Text: p.Text, Usage: usage, Began: p.Began, KeptAt: p.At,
	})
}

// Progress implements progress.Store.
func (s *Store) Progress(ctx context.Context, runID uuid.UUID) (progress.Kept, error) {
	row, err := s.q(ctx).Progress(ctx, runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return progress.Kept{}, assistant.ErrNotFound
	}
	if err != nil {
		return progress.Kept{}, err
	}
	p := progress.Kept{
		RunID: row.ReplyID, RequestedBy: row.RequestedBy, Confirmation: maybe.Value(row.ConfirmationID),
		Text: row.Text, Began: row.Began, At: row.KeptAt,
	}
	if err := json.Unmarshal(row.Turns, &p.Turns); err != nil {
		return progress.Kept{}, fmt.Errorf("progress of %s: %w", runID, err)
	}
	if len(row.Usage) > 0 {
		var u unrecorded
		if err := json.Unmarshal(row.Usage, &u); err != nil {
			return progress.Kept{}, fmt.Errorf("progress of %s: %w", runID, err)
		}
		c := u.Paid
		p.Usage = u.Usage
		p.Paid = runs.Charge{Payer: c.Payer, KeyID: c.KeyID, KeyScope: c.KeyScope, PersonID: c.PersonID, At: c.At}
	}
	return p, nil
}

// TakeDecided implements progress.Store.
func (s *Store) TakeDecided(ctx context.Context, p progress.Kept, by runs.Resumer) (bool, error) {
	turns, err := json.Marshal(p.Turns)
	if err != nil {
		return false, fmt.Errorf("encode the turns: %w", err)
	}
	took := false
	err = s.db.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		n, err := q.TakeConfirmation(ctx, gen.TakeConfirmationParams{ID: p.Confirmation, At: p.At, ResumedBy: string(by)})
		if err != nil || n == 0 {
			return err
		}
		took = true
		return q.KeepDecided(ctx, gen.KeepDecidedParams{
			ReplyID: p.RunID, RequestedBy: p.RequestedBy, ConfirmationID: p.Confirmation, Turns: turns, Text: p.Text, KeptAt: p.At,
		})
	})
	return took && err == nil, err
}

// SettleProgress implements progress.Store.
func (s *Store) SettleProgress(ctx context.Context, r runs.Run, at time.Time) (bool, error) {
	settled, event := false, s.usageChanged(ctx, r)
	err := s.changes.inTxOf(ctx, func(q *gen.Queries) ([]assistant.Event, error) {
		n, err := q.TakeProgressUsage(ctx, gen.TakeProgressUsageParams{ReplyID: r.ID, KeptAt: at})
		if err != nil || n == 0 {
			return nil, err
		}
		settled = true
		return []assistant.Event{event}, q.FinishRun(ctx, finishOf(r))
	})
	return settled && err == nil, err
}

// DropProgress implements progress.Store.
func (s *Store) DropProgress(ctx context.Context, runID, confirmation uuid.UUID) error {
	return s.q(ctx).DropProgress(ctx, gen.DropProgressParams{ReplyID: runID, ConfirmationID: nullable(confirmation)})
}

// LeftProgress implements progress.Store.
func (s *Store) LeftProgress(ctx context.Context, before time.Time) ([]chat.AnswerJob, error) {
	rows, err := s.q(ctx).LeftProgress(ctx, before)
	out := make([]chat.AnswerJob, 0, len(rows))
	for _, r := range rows {
		out = append(out, chat.AnswerJob{ReplyID: r.ReplyID, AssistantID: r.AssistantID, RequestedBy: r.RequestedBy})
	}
	return out, err
}

// PruneProgress implements progress.Store.
func (s *Store) PruneProgress(ctx context.Context, before time.Time) error {
	return s.q(ctx).PruneProgress(ctx, before)
}
