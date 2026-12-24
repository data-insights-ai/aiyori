// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

func holdsRetention(t *testing.T, s documents.Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	d, other := document(uuid.NewV7(), ada), document(uuid.NewV7(), ada)
	other.UpdatedAt = at.Add(time.Hour)
	for _, one := range []documents.Document{d, other} {
		if err := insert(ctx, t, s, one, 5); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(got []uuid.UUID, err error) []uuid.UUID {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	later, soon := at.Add(time.Minute), at.Add(2*time.Hour)
	for what, c := range map[string]struct {
		e     records.Expiry
		after uuid.UUID
		want  []uuid.UUID
	}{
		"in every conversation": {records.Expiry{Before: later}, uuid.UUID{}, []uuid.UUID{d.ID}},
		"in one":                {records.Expiry{Before: soon, Channel: other.ChannelID}, uuid.UUID{}, []uuid.UUID{other.ID}},
		"behind the first":      {records.Expiry{Before: soon}, d.ID, []uuid.UUID{other.ID}},
		"none that old":         {records.Expiry{Before: at}, uuid.UUID{}, nil},
	} {
		if got := ids(s.Expiring(ctx, c.e, c.after, 5)); !slices.Equal(got, c.want) {
			t.Errorf("expiring %s: %v, want %v", what, got, c.want)
		}
	}
	if got, err := s.OfMessages(ctx, []uuid.UUID{other.MessageID, uuid.NewV7()}); err != nil || len(got) != 1 || got[0].ID != other.ID {
		t.Errorf("of its message: %+v %v", got, err)
	}
	prunes(t, s, d, ada)
}

// holdsReplacedRetention: a channel's document does not expire, and counts
// from its replacement afterwards.
func holdsReplacedRetention(t *testing.T, s documents.Store) {
	ctx, channel := t.Context(), uuid.NewV7()
	first, second := document(channel, uuid.NewV7()), document(channel, uuid.NewV7())
	for _, d := range []documents.Document{first, second} {
		if err := insert(ctx, t, s, d, 5); err != nil {
			t.Fatal(err)
		}
	}
	replaced := at.Add(time.Hour)
	for _, set := range []struct {
		id   uuid.UUID
		when time.Time
	}{{first.ID, at}, {second.ID, replaced}} {
		err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
			_, err := tx.SetChannelDocument(ctx, channel, set.id, set.when)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for what, c := range map[string]struct {
		before time.Time
		want   []uuid.UUID
	}{
		"up to the replacement": {replaced, nil},
		"after it":              {replaced.Add(time.Second), []uuid.UUID{first.ID}},
	} {
		got, err := s.Expiring(ctx, records.Expiry{Before: c.before, Channel: channel}, uuid.UUID{}, 5)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("expiring %s: %v %v, want %v", what, got, err, c.want)
		}
	}
	of, err := s.OfMessages(ctx, []uuid.UUID{second.MessageID})
	if err != nil || len(of) != 1 || !of[0].ChannelDocument {
		t.Errorf("the channel's by its message: %+v %v", of, err)
	}
}

// prunable reports whether a cut removes something of the document.
func (v versioned) prunable(c documents.Cut) bool {
	v.t.Helper()
	got, err := v.s.Prunable(v.t.Context(), c, uuid.UUID{}, 5)
	if err != nil {
		v.t.Fatal(err)
	}
	return slices.Contains(got, v.id)
}

// prune cuts the document and answers what is left: the first commit and
// the versions.
func (v versioned) prune(c documents.Cut) (first int, versions []int) {
	v.t.Helper()
	ctx := v.t.Context()
	err := v.s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
		if err := tx.Lock(ctx, v.id); err != nil {
			return err
		}
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		return tx.Prune(ctx, v.id, c)
	})
	if err != nil {
		v.t.Fatal(err)
	}
	if first, err = v.s.FirstCommit(ctx, v.id); err != nil {
		v.t.Fatal(err)
	}
	left, err := v.s.Versions(ctx, v.id, 0, 5)
	if err != nil {
		v.t.Fatal(err)
	}
	for _, one := range left {
		versions = append(versions, one.Version)
	}
	return first, versions
}

// prunes writes three commits with versions 1 and 2 and cuts them.
func prunes(t *testing.T, s documents.Store, d documents.Document, by uuid.UUID) {
	ctx, v, later := t.Context(), versioned{t, s, d.ID}, at.Add(time.Minute)
	appended(ctx, t, s, d.ID, by, uuid.NewV7(), 1)
	if first, err := s.FirstCommit(ctx, d.ID); err != nil || first != 1 || v.prunable(documents.Cut{Commits: later}) {
		t.Errorf("a commit no version was looked at for is prunable, or not the first: %d %v", first, err)
	}
	v.keep(1, 0, "one")
	appended(ctx, t, s, d.ID, by, uuid.NewV7(), 2)
	v.keep(2, 1, "two")
	appended(ctx, t, s, d.ID, by, uuid.NewV7(), 3)
	all := documents.Cut{Commits: later, Versions: later}
	if v.prunable(documents.Cut{Commits: at, Versions: at}) || v.prunable(documents.Cut{Channel: uuid.NewV7(), Commits: later}) || !v.prunable(all) {
		t.Error("prunable is what is older, in the conversation named")
	}
	if first, versions := v.prune(documents.Cut{Channel: d.ChannelID, Versions: later}); first != 1 || !slices.Equal(versions, []int{2}) {
		t.Errorf("the versions alone, but the newest: commits from %d, versions %v", first, versions)
	}
	if first, versions := v.prune(all); first != 3 || !slices.Equal(versions, []int{2}) {
		t.Errorf("both: commits from %d, versions %v", first, versions)
	}
	if got, err := s.Commits(ctx, d.ID, 0, 5, 1<<20); err != nil || len(got) != 0 || v.prunable(all) {
		t.Errorf("commits after a gap: %+v %v", got, err)
	}
}

func holdsNaming(t *testing.T, s documents.Store) {
	ctx, creator, writer, author := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	d, other := document(uuid.NewV7(), creator), document(uuid.NewV7(), uuid.NewV7())
	for _, one := range []documents.Document{d, other} {
		if err := insert(ctx, t, s, one, 5); err != nil {
			t.Fatal(err)
		}
	}
	appended(ctx, t, s, d.ID, author, uuid.NewV7(), 1)
	versioned{t, s, d.ID}.keep(1, 0, "one")
	appended(ctx, t, s, d.ID, writer, uuid.NewV7(), 2)
	for name, person := range map[string]uuid.UUID{"creator": creator, "writer": writer, "author": author} {
		people := []uuid.UUID{person, uuid.NewV7()}
		among, err := s.Naming(ctx, people, []uuid.UUID{d.ID, other.ID})
		all, allErr := s.NamingAfter(ctx, people, uuid.UUID{}, 5)
		behind, behindErr := s.NamingAfter(ctx, people, d.ID, 5)
		if err != nil || allErr != nil || behindErr != nil || !slices.Equal(among, []uuid.UUID{d.ID}) || !slices.Equal(all, among) || len(behind) != 0 {
			t.Errorf("naming the %s: %v %v, %v %v, behind it %v %v", name, among, err, all, allErr, behind, behindErr)
		}
	}
	wrote, err := s.VersionsBy(ctx, author, documents.Version{}, 5)
	if err != nil || len(wrote) != 1 || wrote[0].DocumentID != d.ID || wrote[0].Version != 1 {
		t.Errorf("versions by the author: %+v %v", wrote, err)
	}
	if next, err := s.VersionsBy(ctx, author, wrote[0], 5); err != nil || len(next) != 0 {
		t.Errorf("behind them: %+v %v", next, err)
	}
	holdsChannels(t, s, d, other, author)
	forget(ctx, t, s, creator, d.ID)
	forget(ctx, t, s, author, d.ID)
	want := []uuid.UUID{other.CreatedBy, writer}
	slices.SortFunc(want, uuid.UUID.Compare)
	named, err := s.NamedPeople(ctx, uuid.UUID{}, 5)
	if err != nil || !slices.Equal(named, want) {
		t.Errorf("named once two are forgotten: %v %v, want %v", named, err, want)
	}
	if next, err := s.NamedPeople(ctx, want[0], 5); err != nil || !slices.Equal(next, want[1:]) {
		t.Errorf("behind the first: %v %v", next, err)
	}
}

// holdsChannels finds the conversations of what a hold covers.
func holdsChannels(t *testing.T, s documents.Store, d, other documents.Document, author uuid.UUID) {
	both := []uuid.UUID{d.ChannelID, other.ChannelID}
	slices.SortFunc(both, uuid.UUID.Compare)
	for name, c := range map[string]struct {
		channels, people []uuid.UUID
		from, to         time.Time
		want             []uuid.UUID
	}{
		"by channel or person": {[]uuid.UUID{other.ChannelID}, []uuid.UUID{author}, time.Time{}, time.Time{}, both},
		"at that time":         {both, nil, at, at.Add(time.Second), both},
		"changed before it":    {both, nil, at.Add(time.Second), time.Time{}, nil},
		"created after it":     {both, nil, time.Time{}, at, nil},
	} {
		got, err := s.HeldChannels(t.Context(), c.channels, c.people, c.from, c.to)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("held %s: %v %v, want %v", name, got, err, c.want)
		}
	}
}
