// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasetstest

import (
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

// Fillers implements datasets.Store.
func (s *Store) Fillers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]datasets.Filler, error) {
	defer s.lock(ctx)()
	out := map[uuid.UUID][]datasets.Filler{}
	for k, f := range s.fillers {
		if slices.Contains(ids, k.dataSet) {
			if f.Pending != nil {
				p := *f.Pending
				p.Rows, p.Count, p.Digest = nil, 0, ""
				f.Pending = &p
			}
			f.AcceptedID, f.AcceptedDigest = uuid.UUID{}, ""
			out[k.dataSet] = append(out[k.dataSet], f)
		}
	}
	for _, fs := range out {
		slices.SortFunc(fs, func(a, b datasets.Filler) int { return a.WorkflowID.Compare(b.WorkflowID) })
	}
	return out, nil
}

// Filler implements datasets.Store.
func (s *Store) Filler(ctx context.Context, id, workflowID uuid.UUID) (datasets.Filler, bool, error) {
	if err := s.inTx(ctx); err != nil {
		return datasets.Filler{}, false, err
	}
	f, ok := s.fillers[fill{id, workflowID}]
	return f, ok, nil
}

// FilledBy implements datasets.Store.
func (s *Store) FilledBy(ctx context.Context, workflowID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock(ctx)()
	var out []uuid.UUID
	for k := range s.fillers {
		if k.workflow == workflowID {
			out = append(out, k.dataSet)
		}
	}
	return page(out, uuid.UUID{}, len(out)), nil
}

// Connect implements datasets.Store.
func (s *Store) Connect(ctx context.Context, workflowID, owner uuid.UUID, ids []uuid.UUID, at time.Time) error {
	if err := s.inTx(ctx); err != nil {
		return err
	}
	maps.DeleteFunc(s.fillers, func(k fill, _ datasets.Filler) bool {
		return k.workflow == workflowID && !slices.Contains(ids, k.dataSet)
	})
	for _, id := range ids {
		k := fill{id, workflowID}
		f, known := s.fillers[k]
		if _, there := s.sets[id]; there && !known {
			s.fillers[k] = datasets.Filler{WorkflowID: workflowID, AgreedBy: owner, AttachedAt: at}
		} else if known && f.AgreedBy != owner {
			f.AgreedBy, f.AttachedAt, f.Pending = uuid.UUID{}, time.Time{}, nil
			s.fillers[k] = f
		}
	}
	return nil
}

func (s *Store) refill(ctx context.Context, match func(fill, datasets.Filler) bool, with func(*datasets.Filler)) (bool, error) {
	defer s.lock(ctx)()
	found := false
	for k, f := range s.fillers {
		if match(k, f) {
			with(&f)
			s.fillers[k], found = f, true
		}
	}
	return found, nil
}

// Attach implements datasets.Store.
func (s *Store) Attach(ctx context.Context, id, workflowID, owner uuid.UUID, at time.Time) (bool, error) {
	return s.refill(ctx, func(k fill, _ datasets.Filler) bool { return k == fill{id, workflowID} }, func(f *datasets.Filler) {
		if f.AgreedBy != owner {
			f.AgreedBy, f.AttachedAt = owner, at
		}
	})
}

// Detach implements datasets.Store.
func (s *Store) Detach(ctx context.Context, id, except uuid.UUID) error {
	_, err := s.refill(ctx, func(k fill, f datasets.Filler) bool {
		return k.dataSet == id && (except == uuid.UUID{} || f.AgreedBy != except)
	}, func(f *datasets.Filler) { f.AgreedBy, f.AttachedAt = uuid.UUID{}, time.Time{} })
	return err
}

// SetPending implements datasets.Store.
func (s *Store) SetPending(ctx context.Context, id, workflowID uuid.UUID, p *datasets.Pending) error {
	_, err := s.refill(ctx, func(k fill, _ datasets.Filler) bool { return k == fill{id, workflowID} }, func(f *datasets.Filler) { f.Pending = p })
	return err
}

func (s *Store) waiting(match func(datasets.Waiting) bool) []datasets.Waiting {
	var out []datasets.Waiting
	for k, f := range s.fillers {
		if f.Pending == nil {
			continue
		}
		d := s.sets[k.dataSet]
		w := datasets.Waiting{Pending: *f.Pending, WorkflowID: k.workflow, DataSetID: k.dataSet, ChannelID: d.ChannelID, Name: d.Name}
		if match(w) {
			out = append(out, w)
		}
	}
	slices.SortFunc(out, func(a, b datasets.Waiting) int { return compare(a, b.At, b.ID) })
	return out
}

func compare(w datasets.Waiting, at time.Time, id uuid.UUID) int {
	if c := w.At.Compare(at); c != 0 {
		return c
	}
	return w.ID.Compare(id)
}

// Pending implements datasets.Store.
func (s *Store) Pending(ctx context.Context, channelID uuid.UUID, afterAt time.Time, after uuid.UUID, limit int) ([]datasets.Waiting, error) {
	defer s.lock(ctx)()
	out := s.waiting(func(w datasets.Waiting) bool {
		return (channelID == uuid.UUID{} || w.ChannelID == channelID) && compare(w, afterAt, after) > 0
	})
	out = out[:min(limit, len(out))]
	for i, w := range out {
		out[i].Rows = w.Rows[:min(datasets.PreviewRows, len(w.Rows))]
	}
	return out, nil
}

// PendingByID implements datasets.Store.
func (s *Store) PendingByID(ctx context.Context, id uuid.UUID) (datasets.Waiting, error) {
	defer s.lock(ctx)()
	out := s.waiting(func(w datasets.Waiting) bool { return w.ID == id })
	if len(out) == 0 {
		return datasets.Waiting{}, datasets.ErrNotFound
	}
	return out[0], nil
}

// DropPending implements datasets.Store.
func (s *Store) DropPending(ctx context.Context, id uuid.UUID) (bool, error) {
	return s.refill(ctx, func(_ fill, f datasets.Filler) bool { return f.Pending != nil && f.Pending.ID == id }, func(f *datasets.Filler) { f.Pending = nil })
}

// ExpirePending implements datasets.Store.
func (s *Store) ExpirePending(ctx context.Context, before time.Time, channelID uuid.UUID, held records.HeldScope) ([]uuid.UUID, error) {
	var out []uuid.UUID
	_, err := s.refill(ctx, func(k fill, f datasets.Filler) bool {
		in := s.sets[k.dataSet].ChannelID
		if f.Pending == nil || !f.Pending.At.Before(before) || channelID != (uuid.UUID{}) && in != channelID ||
			inScope(held, datasets.KeptRow{Row: datasets.Row{By: f.Pending.By}, ChannelID: in}) {
			return false
		}
		out = append(out, in)
		return true
	}, func(f *datasets.Filler) { f.Pending = nil })
	return out, err
}

// Decide implements datasets.Store.
func (s *Store) Decide(ctx context.Context, id uuid.UUID, accepted bool) (bool, error) {
	return s.refill(ctx, func(_ fill, f datasets.Filler) bool { return f.Pending != nil && f.Pending.ID == id }, func(f *datasets.Filler) {
		if accepted {
			f.Accepted, f.AcceptedID, f.AcceptedDigest = f.Pending.Columns, id, f.Pending.Digest
		} else {
			f.Rejected = id
		}
		f.Pending = nil
	})
}
