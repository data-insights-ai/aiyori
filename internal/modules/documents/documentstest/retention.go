// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// LockHolds implements documents.Store; InTx already serializes.
func (s *Store) LockHolds(context.Context) error { return errNoTx }

// Prune implements documents.Store.
func (s *Store) Prune(context.Context, uuid.UUID, documents.Cut) error { return errNoTx }

// ForgetPeople implements documents.Store.
func (s *Store) ForgetPeople(context.Context, uuid.UUID, []uuid.UUID) error { return errNoTx }

// OfMessages implements documents.Store.
func (s *Store) OfMessages(ctx context.Context, messageIDs []uuid.UUID) ([]documents.Document, error) {
	return locked(ctx, s, func(t tx) ([]documents.Document, error) { return t.OfMessages(ctx, messageIDs) })
}

// FirstCommit implements documents.Store.
func (s *Store) FirstCommit(ctx context.Context, id uuid.UUID) (int, error) {
	return locked(ctx, s, func(t tx) (int, error) { return t.FirstCommit(ctx, id) })
}

// Expiring implements documents.Store.
func (s *Store) Expiring(ctx context.Context, e records.Expiry, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.Expiring(ctx, e, after, limit) })
}

// Prunable implements documents.Store.
func (s *Store) Prunable(ctx context.Context, c documents.Cut, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.Prunable(ctx, c, after, limit) })
}

// Naming implements documents.Store.
func (s *Store) Naming(ctx context.Context, people, ids []uuid.UUID) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.Naming(ctx, people, ids) })
}

// NamingAfter implements documents.Store.
func (s *Store) NamingAfter(ctx context.Context, people []uuid.UUID, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.NamingAfter(ctx, people, after, limit) })
}

// NamedPeople implements documents.Store.
func (s *Store) NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.NamedPeople(ctx, after, limit) })
}

// ForgetSetters implements documents.Store.
func (s *Store) ForgetSetters(ctx context.Context, people []uuid.UUID) error {
	defer s.lock(ctx)()
	return tx{s}.ForgetSetters(ctx, people)
}

// VersionsBy implements documents.Store.
func (s *Store) VersionsBy(ctx context.Context, person uuid.UUID, after documents.Version, limit int) ([]documents.Version, error) {
	return locked(ctx, s, func(t tx) ([]documents.Version, error) { return t.VersionsBy(ctx, person, after, limit) })
}

// HeldChannels implements documents.Store.
func (s *Store) HeldChannels(ctx context.Context, channels, people []uuid.UUID, from, to time.Time) ([]uuid.UUID, error) {
	return locked(ctx, s, func(t tx) ([]uuid.UUID, error) { return t.HeldChannels(ctx, channels, people, from, to) })
}

func (t tx) LockHolds(context.Context) error { return nil }

func (t tx) OfMessages(_ context.Context, messageIDs []uuid.UUID) ([]documents.Document, error) {
	return t.where(func(d documents.Document) bool { return slices.Contains(messageIDs, d.MessageID) }), nil
}

func (t tx) FirstCommit(_ context.Context, id uuid.UUID) (int, error) {
	if all := t.s.docs[id].commits; len(all) > 0 {
		return all[0].Version, nil
	}
	return 0, nil
}

// idsAfter are the ids behind after of the documents keep takes.
func (t tx) idsAfter(after uuid.UUID, limit int, keep func(kept) bool) []uuid.UUID {
	out := []uuid.UUID{}
	for _, d := range t.where(func(d documents.Document) bool { return d.ID.Compare(after) > 0 && keep(t.s.docs[d.ID]) }) {
		out = append(out, d.ID)
	}
	return out[:min(limit, len(out))]
}

func in(channel uuid.UUID, d kept) bool { return channel == (uuid.UUID{}) || d.ChannelID == channel }

func (t tx) Expiring(_ context.Context, e records.Expiry, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return t.idsAfter(after, limit, func(d kept) bool {
		return in(e.Channel, d) && d.UpdatedAt.Before(e.Before) && !d.ChannelDocument && d.until.Before(e.Before)
	}), nil
}

// pruned is the document once c cut it.
func pruned(d kept, c documents.Cut) kept {
	upTo := 0
	for _, m := range d.commits {
		if m.Version <= d.saved && m.At.Before(c.Commits) {
			upTo = m.Version
		}
	}
	newest := 0
	for _, v := range d.versions {
		newest = max(newest, v.Version.Version)
	}
	d.commits = slices.DeleteFunc(slices.Clone(d.commits), func(m documents.Commit) bool { return m.Version <= upTo })
	d.versions = slices.DeleteFunc(slices.Clone(d.versions), func(v keptVersion) bool {
		return v.Version.Version < newest && v.At.Before(c.Versions)
	})
	d.sealed = d.sealed.prune(c.Versions)
	d.edits = slices.DeleteFunc(slices.Clone(d.edits), func(e documents.Edit) bool { return e.Removed || e.At.Before(c.Versions) })
	for i, e := range d.edits {
		if e.Rejected {
			d.edits[i] = withoutText(e)
		}
	}
	return d
}

func (t tx) Prunable(_ context.Context, c documents.Cut, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return t.idsAfter(after, limit, func(d kept) bool {
		p := pruned(d, c)
		text := func(e documents.Edit) bool { return e.Rejected && string(e.Text) != "[]" }
		return in(c.Channel, d) && (len(p.commits) < len(d.commits) || len(p.versions) < len(d.versions) || len(p.edits) < len(d.edits) ||
			len(p.sealed.all()) < len(d.sealed.all()) || slices.ContainsFunc(d.edits, text))
	}), nil
}

func (t tx) Prune(_ context.Context, id uuid.UUID, c documents.Cut) error {
	if d, ok := t.s.docs[id]; ok {
		t.s.docs[id] = pruned(d, c)
	}
	return nil
}

// names are the accounts a document names, some more than once.
func (d kept) names() []uuid.UUID {
	out := []uuid.UUID{d.CreatedBy, d.UpdatedBy}
	for _, c := range d.commits {
		out = append(out, c.By)
	}
	for _, v := range d.versions {
		out = append(out, v.Authors...)
	}
	for _, e := range d.sealed.all() {
		out = append(out, e.By)
	}
	for _, e := range d.edits {
		out = append(out, e.By, e.For, e.AcceptedBy)
	}
	return slices.DeleteFunc(out, func(id uuid.UUID) bool { return id == (uuid.UUID{}) })
}

func (d kept) namesOne(people []uuid.UUID) bool {
	return slices.ContainsFunc(d.names(), func(id uuid.UUID) bool { return slices.Contains(people, id) })
}

func (t tx) Naming(_ context.Context, people, ids []uuid.UUID) ([]uuid.UUID, error) {
	return t.idsAfter(uuid.UUID{}, len(ids), func(d kept) bool { return slices.Contains(ids, d.ID) && d.namesOne(people) }), nil
}

func (t tx) NamingAfter(_ context.Context, people []uuid.UUID, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return t.idsAfter(after, limit, func(d kept) bool { return d.namesOne(people) }), nil
}

func (t tx) NamedPeople(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	all := []uuid.UUID{t.s.policy.UpdatedBy}
	for _, d := range t.s.docs {
		all = append(all, d.names()...)
	}
	slices.SortFunc(all, uuid.UUID.Compare)
	all = slices.DeleteFunc(slices.Compact(all), func(id uuid.UUID) bool { return id.Compare(after) <= 0 })
	return all[:min(limit, len(all))], nil
}

func (t tx) ForgetPeople(_ context.Context, id uuid.UUID, people []uuid.UUID) error {
	d, ok := t.s.docs[id]
	if !ok {
		return nil
	}
	drop(people, &d.CreatedBy, &d.UpdatedBy)
	d.commits, d.versions = slices.Clone(d.commits), slices.Clone(d.versions)
	for i := range d.commits {
		drop(people, &d.commits[i].By)
	}
	for i, v := range d.versions {
		d.versions[i].Authors = slices.DeleteFunc(slices.Clone(v.Authors), func(a uuid.UUID) bool { return slices.Contains(people, a) })
	}
	d.sealed = d.sealed.forget(people)
	d.edits = slices.Clone(d.edits)
	for i := range d.edits {
		drop(people, &d.edits[i].By, &d.edits[i].For, &d.edits[i].AcceptedBy)
	}
	t.s.docs[id] = d
	return nil
}

func (t tx) ForgetSetters(_ context.Context, people []uuid.UUID) error {
	drop(people, &t.s.policy.UpdatedBy)
	return nil
}

func drop(people []uuid.UUID, ids ...*uuid.UUID) {
	for _, id := range ids {
		if slices.Contains(people, *id) {
			*id = uuid.UUID{}
		}
	}
}

func (t tx) VersionsBy(_ context.Context, person uuid.UUID, after documents.Version, limit int) ([]documents.Version, error) {
	order := func(a, b documents.Version) int {
		return cmp.Or(a.DocumentID.Compare(b.DocumentID), cmp.Compare(a.Version, b.Version))
	}
	out := []documents.Version{}
	for _, d := range t.s.docs {
		for _, v := range d.versions {
			if slices.Contains(v.Authors, person) && order(v.Version, after) > 0 {
				out = append(out, v.Version)
			}
		}
	}
	slices.SortFunc(out, order)
	return out[:min(limit, len(out))], nil
}

func (t tx) HeldChannels(_ context.Context, channels, people []uuid.UUID, from, to time.Time) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	for _, d := range t.s.docs {
		lived := (from.IsZero() || !d.UpdatedAt.Before(from) || !d.edited().Before(from)) && (to.IsZero() || d.CreatedAt.Before(to))
		if lived && (slices.Contains(channels, d.ChannelID) || d.namesOne(people)) {
			out = append(out, d.ChannelID)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return slices.Compact(out), nil
}
