// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

type keptVersion struct {
	documents.Version
	state documents.State
}

// Unsaved implements documents.Store.
func (s *Store) Unsaved(ctx context.Context, quietSince time.Time, many, bytes, limit int) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.Unsaved(ctx, quietSince, many, bytes, limit) })
}

// MarkSaved implements documents.Store.
func (s *Store) MarkSaved(context.Context, uuid.UUID, int) (bool, error) { return false, errNoTx }

// InsertVersion implements documents.Store.
func (s *Store) InsertVersion(context.Context, documents.Version, documents.State, int) error {
	return errNoTx
}

// Causes implements documents.Store.
func (s *Store) Causes(ctx context.Context, id uuid.UUID, after, upTo int) ([]documents.Cause, error) {
	return locked(ctx, s, func(t tx) ([]documents.Cause, error) { return t.Causes(ctx, id, after, upTo) })
}

func (t tx) Causes(_ context.Context, id uuid.UUID, after, upTo int) ([]documents.Cause, error) {
	out := []documents.Cause{}
	for _, c := range t.s.docs[id].commits {
		if c.Version > after && c.Version <= upTo && !slices.Contains(out, c.Cause) {
			out = append(out, c.Cause)
		}
	}
	return out, nil
}

// Versions implements documents.Store.
func (s *Store) Versions(ctx context.Context, id uuid.UUID, before, limit int) ([]documents.Version, error) {
	return locked(ctx, s, func(t tx) ([]documents.Version, error) { return t.Versions(ctx, id, before, limit) })
}

// VersionState implements documents.Store.
func (s *Store) VersionState(ctx context.Context, id uuid.UUID, version int) (documents.Version, documents.State, error) {
	defer s.lock(ctx)()
	return tx{s}.VersionState(ctx, id, version)
}

func (t tx) Unsaved(_ context.Context, quietSince time.Time, many, bytes, limit int) ([]uuid.UUID, error) {
	due := t.where(func(d documents.Document) bool {
		k, size := t.s.docs[d.ID], 0
		for _, c := range k.commits {
			if c.Version > k.saved {
				size += len(c.Steps)
			}
		}
		n := d.Version - k.saved
		return n > 0 && (n >= many || size >= bytes || !d.UpdatedAt.After(quietSince))
	})
	slices.SortStableFunc(due, func(a, b documents.Document) int { return a.UpdatedAt.Compare(b.UpdatedAt) })
	out := []uuid.UUID{}
	for _, d := range due[:min(limit, len(due))] {
		out = append(out, d.ID)
	}
	return out, nil
}

func (t tx) MarkSaved(_ context.Context, id uuid.UUID, version int) (bool, error) {
	d, ok := t.s.docs[id]
	if !ok || d.saved >= version {
		return false, nil
	}
	d.saved = version
	t.s.docs[id] = d
	return true, nil
}

func (t tx) InsertVersion(_ context.Context, v documents.Version, state documents.State, after int) error {
	d := t.s.docs[v.DocumentID]
	v.Authors = []uuid.UUID{}
	for _, c := range d.commits {
		if c.Version > after && c.Version <= v.Version && c.By != (uuid.UUID{}) && !slices.Contains(v.Authors, c.By) {
			v.Authors = append(v.Authors, c.By)
		}
	}
	slices.SortFunc(v.Authors, uuid.UUID.Compare)
	d.versions = append(slices.Clone(d.versions), keptVersion{Version: v, state: state})
	t.s.docs[v.DocumentID] = d
	return nil
}

func (t tx) Versions(_ context.Context, id uuid.UUID, before, limit int) ([]documents.Version, error) {
	out := []documents.Version{}
	for _, v := range slices.Backward(t.s.docs[id].versions) {
		if len(out) < limit && (before == 0 || v.Version.Version < before) {
			out = append(out, v.Version)
		}
	}
	return out, nil
}

func (t tx) VersionState(_ context.Context, id uuid.UUID, version int) (documents.Version, documents.State, error) {
	for _, v := range t.s.docs[id].versions {
		if v.Version.Version == version {
			return v.Version, v.state, nil
		}
	}
	return documents.Version{}, documents.State{}, documents.ErrNotFound
}

// Wrote implements documents.Store.
func (s *Store) Wrote(ctx context.Context, id uuid.UUID, after int, text string) (uuid.UUID, error) {
	return locked(ctx, s, func(t tx) (uuid.UUID, error) { return t.Wrote(ctx, id, after, text) })
}

func (t tx) Wrote(_ context.Context, id uuid.UUID, after int, text string) (uuid.UUID, error) {
	for _, c := range t.s.docs[id].commits {
		if c.Version > after && strings.Contains(string(c.Steps), text) {
			return c.By, nil
		}
	}
	return uuid.UUID{}, nil
}
