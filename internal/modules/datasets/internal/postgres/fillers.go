// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/internal/postgres/gen"
)

// Fillers implements datasets.Store.
func (s *Store) Fillers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]datasets.Filler, error) {
	rows, err := s.q(ctx).FillersOf(ctx, list(ids))
	out := map[uuid.UUID][]datasets.Filler{}
	for _, r := range rows {
		f, err := fillerOf(gen.DatasetsFiller{
			WorkflowID: r.WorkflowID, AgreedBy: r.AgreedBy, AttachedAt: r.AttachedAt, Accepted: r.Accepted, RejectedID: r.RejectedID,
			PendingID: r.PendingID, PendingAs: r.PendingAs, PendingBy: r.PendingBy, PendingAt: r.PendingAt,
		})
		if err != nil {
			return nil, err
		}
		out[r.DataSetID] = append(out[r.DataSetID], f)
	}
	return out, err
}

// Filler implements datasets.Store.
func (s *Store) Filler(ctx context.Context, id, workflowID uuid.UUID) (datasets.Filler, bool, error) {
	q, err := s.tx(ctx, "Filler")
	if err != nil {
		return datasets.Filler{}, false, err
	}
	rows, err := q.LockFiller(ctx, gen.LockFillerParams{DataSetID: id, WorkflowID: workflowID})
	if err != nil || len(rows) == 0 {
		return datasets.Filler{}, false, err
	}
	f, err := fillerOf(rows[0])
	return f, err == nil, err
}

// FilledBy implements datasets.Store.
func (s *Store) FilledBy(ctx context.Context, workflowID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).FilledBy(ctx, workflowID)
}

// Connect implements datasets.Store.
func (s *Store) Connect(ctx context.Context, workflowID, owner uuid.UUID, ids []uuid.UUID, at time.Time) error {
	q, err := s.tx(ctx, "Connect")
	if err != nil {
		return err
	}
	if err := q.DropFillers(ctx, gen.DropFillersParams{WorkflowID: workflowID, Keep: list(ids)}); err != nil {
		return err
	}
	for _, id := range ids {
		if err := q.AddFiller(ctx, gen.AddFillerParams{WorkflowID: workflowID, AgreedBy: owner, DataSetID: id, At: at}); err != nil {
			return err
		}
	}
	return nil
}

// Attach implements datasets.Store.
func (s *Store) Attach(ctx context.Context, id, workflowID, owner uuid.UUID, at time.Time) (bool, error) {
	n, err := s.q(ctx).Attach(ctx, gen.AttachParams{AgreedBy: owner, At: at, DataSetID: id, WorkflowID: workflowID})
	return n > 0, err
}

// Detach implements datasets.Store.
func (s *Store) Detach(ctx context.Context, id, except uuid.UUID) error {
	return s.q(ctx).Detach(ctx, gen.DetachParams{DataSetID: id, Person: idPtr(except)})
}

// SetPending implements datasets.Store.
func (s *Store) SetPending(ctx context.Context, id, workflowID uuid.UUID, p *datasets.Pending) error {
	in := gen.SetPendingParams{DataSetID: id, WorkflowID: workflowID}
	if p != nil {
		rows, err := json.Marshal(p.Rows)
		if err != nil {
			return fmt.Errorf("encode rows: %w", err)
		}
		in.PendingDigest = &p.Digest
		in.PendingID, in.Pending, in.PendingAs, in.PendingBy, in.PendingAt = idPtr(p.ID), rows, &p.Columns, idPtr(p.By), timePtr(p.At)
	}
	return s.q(ctx).SetPending(ctx, in)
}

// Pending implements datasets.Store.
func (s *Store) Pending(ctx context.Context, channelID uuid.UUID, afterAt time.Time, after uuid.UUID, limit int) ([]datasets.Waiting, error) {
	rows, err := s.q(ctx).Pending(ctx, gen.PendingParams{
		InChannel: idPtr(channelID), AfterAt: afterAt, After: after, RowLimit: safecast.IntToInt32(limit),
	})
	if err != nil {
		return nil, err
	}
	return each(rows, waitingOf)
}

// PendingByID implements datasets.Store.
func (s *Store) PendingByID(ctx context.Context, id uuid.UUID) (datasets.Waiting, error) {
	rows, err := s.q(ctx).PendingByID(ctx, id)
	if err == nil && len(rows) == 0 {
		err = datasets.ErrNotFound
	}
	if err != nil {
		return datasets.Waiting{}, err
	}
	return waitingOf(gen.PendingRow(rows[0]))
}

// DropPending implements datasets.Store.
func (s *Store) DropPending(ctx context.Context, id uuid.UUID) (bool, error) {
	n, err := s.q(ctx).DropPending(ctx, id)
	return n > 0, err
}

// ExpirePending implements datasets.Store.
func (s *Store) ExpirePending(ctx context.Context, before time.Time, channelID uuid.UUID, held records.HeldScope) ([]uuid.UUID, error) {
	return s.q(ctx).ExpirePending(ctx, gen.ExpirePendingParams{
		Before: before, InChannel: idPtr(channelID), Channels: list(held.Channels), People: list(held.Custodians),
	})
}

// Decide implements datasets.Store.
func (s *Store) Decide(ctx context.Context, id uuid.UUID, accepted bool) (bool, error) {
	decide := s.q(ctx).RejectPending
	if accepted {
		decide = s.q(ctx).AcceptPending
	}
	n, err := decide(ctx, id)
	return n > 0, err
}

func fillerOf(r gen.DatasetsFiller) (datasets.Filler, error) {
	f := datasets.Filler{
		WorkflowID: r.WorkflowID, AgreedBy: idOf(r.AgreedBy), AttachedAt: timeOf(r.AttachedAt), Accepted: textOf(r.Accepted), Rejected: idOf(r.RejectedID),
		AcceptedID: idOf(r.AcceptedID), AcceptedDigest: textOf(r.AcceptedDigest),
	}
	if r.PendingID == nil {
		return f, nil
	}
	p := datasets.Pending{
		ID: *r.PendingID, Digest: textOf(r.PendingDigest), Columns: textOf(r.PendingAs), By: idOf(r.PendingBy), At: timeOf(r.PendingAt),
	}
	if r.Pending != nil {
		if err := json.Unmarshal(r.Pending, &p.Rows); err != nil {
			return datasets.Filler{}, fmt.Errorf("read the write %s that waits: %w", p.ID, err)
		}
	}
	f.Pending = &p
	return f, nil
}

func waitingOf(r gen.PendingRow) (datasets.Waiting, error) {
	f, err := fillerOf(gen.DatasetsFiller{
		DataSetID: r.DataSetID, WorkflowID: r.WorkflowID, PendingID: r.PendingID, Pending: r.Pending,
		PendingAs: r.PendingAs, PendingBy: r.PendingBy, PendingAt: r.PendingAt,
	})
	if err != nil {
		return datasets.Waiting{}, err
	}
	f.Pending.Count = int(r.PendingCount)
	return datasets.Waiting{Pending: *f.Pending, WorkflowID: r.WorkflowID, DataSetID: r.DataSetID, ChannelID: r.ChannelID, Name: r.Name}, nil
}
