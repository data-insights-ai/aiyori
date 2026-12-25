// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// sealed is what the store keeps of a sealed document.
type sealed struct {
	documents.Sealing
	snapshotAt time.Time
	entries    []documents.Entry
	objections []documents.Entry
}

// at is s with whether its newest snapshot is contested.
func (s sealed) at() documents.Sealing {
	out := s.Sealing
	out.Contested = !s.Settled && slices.ContainsFunc(s.objections, func(e documents.Entry) bool { return e.Version == s.Snapshot })
	return out
}

func (t tx) InsertSealed(ctx context.Context, first documents.Entry, epoch int64) error {
	d, ok := t.s.docs[first.DocumentID]
	if !ok || d.sealed != nil {
		return documents.ErrConflict
	}
	d.sealed = &sealed{}
	t.s.docs[first.DocumentID] = d
	stored, err := t.AppendSealed(ctx, first, epoch)
	if err == nil && !stored {
		return documents.ErrConflict
	}
	return err
}

func (t tx) AppendSealed(_ context.Context, e documents.Entry, epoch int64) (bool, error) {
	d, ok := t.s.docs[e.DocumentID]
	if !ok || d.sealed == nil || d.Version != e.Version-1 {
		return false, nil
	}
	next := *d.sealed
	next.entries = append(slices.Clone(next.entries), e)
	d.Version, d.saved = e.Version, e.Version
	switch e.Kind {
	case documents.EntrySnapshot:
		next.Sealing, next.snapshotAt = documents.Sealing{Snapshot: e.Version, Epoch: epoch}, e.At
	case documents.EntrySettling:
		next.Settled = true
	}
	if e.Kind != documents.EntrySnapshot {
		d.UpdatedBy, d.UpdatedAt = e.By, e.At
	}
	d.sealed = &next
	t.s.docs[e.DocumentID] = d
	return true, nil
}

func (t tx) InsertObjection(_ context.Context, e documents.Entry) (bool, error) {
	d := t.s.docs[e.DocumentID]
	had := func(o documents.Entry) bool { return o.Version == e.Version && o.By == e.By && e.By != uuid.UUID{} }
	if slices.ContainsFunc(d.sealed.objections, had) {
		return false, nil
	}
	next := *d.sealed
	next.objections = append(slices.Clone(next.objections), e)
	d.sealed = &next
	t.s.docs[e.DocumentID] = d
	return true, nil
}

func (t tx) Sealings(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]documents.Sealing, error) {
	out := map[uuid.UUID]documents.Sealing{}
	for _, id := range ids {
		if s := t.s.docs[id].sealed; s != nil {
			out[id] = s.at()
		}
	}
	return out, nil
}

func (t tx) SealedByRef(_ context.Context, id, ref uuid.UUID) (documents.Entry, error) {
	for _, e := range t.s.docs[id].sealed.all() {
		if e.Ref == ref {
			return e, nil
		}
	}
	return documents.Entry{}, documents.ErrNotFound
}

func (t tx) SealedAfter(_ context.Context, id uuid.UUID, after, limit, bytes int) ([]documents.Entry, error) {
	s := t.s.docs[id].sealed
	if s == nil {
		return nil, nil
	}
	i := slices.IndexFunc(s.entries, func(e documents.Entry) bool { return e.Version == after+1 })
	if i < 0 {
		return nil, nil
	}
	return page(s.entries[i:], limit, bytes), nil
}

func (t tx) Objections(_ context.Context, id uuid.UUID, version int, after uuid.UUID, limit, bytes int) ([]documents.Entry, error) {
	s := t.s.docs[id].sealed
	if s == nil {
		return nil, nil
	}
	to := slices.DeleteFunc(slices.Clone(s.objections), func(e documents.Entry) bool { return e.Version != version || e.Ref.Compare(after) <= 0 })
	slices.SortFunc(to, func(a, b documents.Entry) int { return a.Ref.Compare(b.Ref) })
	return page(to, limit, bytes), nil
}

// page are the first of entries, up to limit and ending with the one that
// brings their size to bytes.
func page(entries []documents.Entry, limit, bytes int) []documents.Entry {
	var out []documents.Entry
	for size := 0; len(out) < min(limit, len(entries)) && size < bytes; {
		e := entries[len(out)]
		size += len(e.Sealed)
		out = append(out, e)
	}
	return out
}

func (t tx) Snapshots(_ context.Context, id uuid.UUID, before, limit int) ([]documents.Version, error) {
	s := t.s.docs[id].sealed
	if s == nil {
		return nil, nil
	}
	var out []documents.Version
	for _, e := range slices.Backward(s.entries) {
		if e.Kind != documents.EntrySnapshot || before != 0 && e.Version >= before || len(out) == limit {
			continue
		}
		v := documents.Version{DocumentID: id, Version: e.Version, At: e.At}
		if e.By != (uuid.UUID{}) {
			v.Authors = []uuid.UUID{e.By}
		}
		out = append(out, v)
	}
	return out, nil
}

func (t tx) MarkDue(_ context.Context, channelID uuid.UUID, before time.Time) ([]documents.Document, error) {
	var out []documents.Document
	for id, d := range t.s.docs {
		in := channelID == (uuid.UUID{}) || d.ChannelID == channelID
		if d.sealed == nil || !in || d.sealed.Due || !d.sealed.snapshotAt.Before(before) || d.Version <= d.sealed.Snapshot {
			continue
		}
		next := *d.sealed
		next.Due = true
		d.sealed = &next
		t.s.docs[id] = d
		out = append(out, d.Document)
	}
	return out, nil
}

func (t tx) SealedBy(_ context.Context, person uuid.UUID, after documents.Entry, limit int) ([]documents.Entry, error) {
	order := func(a, b documents.Entry) int {
		return cmp.Or(a.DocumentID.Compare(b.DocumentID), a.Ref.Compare(b.Ref))
	}
	out := []documents.Entry{}
	for _, d := range t.s.docs {
		for _, e := range d.sealed.all() {
			if e.By == person && order(e, after) > 0 {
				out = append(out, e)
			}
		}
	}
	slices.SortFunc(out, order)
	return out[:min(limit, len(out))], nil
}

func (t tx) SealedHistory(_ context.Context, id uuid.UUID, after documents.Entry, limit int) ([]documents.Entry, error) {
	order := func(a, b documents.Entry) int { return cmp.Or(cmp.Compare(a.Version, b.Version), a.Ref.Compare(b.Ref)) }
	out := slices.DeleteFunc(t.s.docs[id].sealed.all(), func(e documents.Entry) bool { return order(e, after) <= 0 })
	slices.SortFunc(out, order)
	return out[:min(limit, len(out))], nil
}

// all are the entries and objections; none of a document that is not
// sealed.
func (s *sealed) all() []documents.Entry {
	if s == nil {
		return nil
	}
	return slices.Concat(s.entries, s.objections)
}

// prune is s without what was sent before a time and a later snapshot
// without open objections covers.
func (s *sealed) prune(before time.Time) *sealed {
	if s == nil || s.at().Contested {
		return s
	}
	next := *s
	keep := slices.IndexFunc(next.entries, func(e documents.Entry) bool { return e.Version >= next.Snapshot || !e.At.Before(before) })
	next.entries = slices.Clone(next.entries[keep:])
	next.objections = slices.DeleteFunc(slices.Clone(next.objections), func(o documents.Entry) bool { return o.Version < next.entries[0].Version })
	return &next
}

// forget is s without the names of people.
func (s *sealed) forget(people []uuid.UUID) *sealed {
	if s == nil {
		return nil
	}
	next := *s
	next.entries, next.objections = slices.Clone(s.entries), slices.Clone(s.objections)
	for _, list := range [][]documents.Entry{next.entries, next.objections} {
		for i := range list {
			drop(people, &list[i].By)
		}
	}
	return &next
}

// InsertSealed implements documents.Store.
func (s *Store) InsertSealed(context.Context, documents.Entry, int64) error { return errNoTx }

// AppendSealed implements documents.Store.
func (s *Store) AppendSealed(context.Context, documents.Entry, int64) (bool, error) {
	return false, errNoTx
}

// InsertObjection implements documents.Store.
func (s *Store) InsertObjection(context.Context, documents.Entry) (bool, error) {
	return false, errNoTx
}

// MarkDue implements documents.Store.
func (s *Store) MarkDue(context.Context, uuid.UUID, time.Time) ([]documents.Document, error) {
	return nil, errNoTx
}

// Sealings implements documents.Store.
func (s *Store) Sealings(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]documents.Sealing, error) {
	return locked(ctx, s, func(t tx) (map[uuid.UUID]documents.Sealing, error) { return t.Sealings(ctx, ids) })
}

// SealedByRef implements documents.Store.
func (s *Store) SealedByRef(ctx context.Context, id, ref uuid.UUID) (documents.Entry, error) {
	return locked(ctx, s, func(t tx) (documents.Entry, error) { return t.SealedByRef(ctx, id, ref) })
}

// SealedAfter implements documents.Store.
func (s *Store) SealedAfter(ctx context.Context, id uuid.UUID, after, limit, bytes int) ([]documents.Entry, error) {
	return locked(ctx, s, func(t tx) ([]documents.Entry, error) { return t.SealedAfter(ctx, id, after, limit, bytes) })
}

// Objections implements documents.Store.
func (s *Store) Objections(ctx context.Context, id uuid.UUID, version int, after uuid.UUID, limit, bytes int) ([]documents.Entry, error) {
	return locked(ctx, s, func(t tx) ([]documents.Entry, error) { return t.Objections(ctx, id, version, after, limit, bytes) })
}

// Snapshots implements documents.Store.
func (s *Store) Snapshots(ctx context.Context, id uuid.UUID, before, limit int) ([]documents.Version, error) {
	return locked(ctx, s, func(t tx) ([]documents.Version, error) { return t.Snapshots(ctx, id, before, limit) })
}

// SealedBy implements documents.Store.
func (s *Store) SealedBy(ctx context.Context, person uuid.UUID, after documents.Entry, limit int) ([]documents.Entry, error) {
	return locked(ctx, s, func(t tx) ([]documents.Entry, error) { return t.SealedBy(ctx, person, after, limit) })
}

// SealedHistory implements documents.Store.
func (s *Store) SealedHistory(ctx context.Context, id uuid.UUID, after documents.Entry, limit int) ([]documents.Entry, error) {
	return locked(ctx, s, func(t tx) ([]documents.Entry, error) { return t.SealedHistory(ctx, id, after, limit) })
}
