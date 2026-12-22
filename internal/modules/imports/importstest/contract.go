// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importstest

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// Told is what a store told and queued so far: how many import.updated
// and how many next steps.
type Told func() (updated, queued int)

// StoreContract is what every imports.Store holds: this package's fake in
// its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store and
// what it told.
func StoreContract(t *testing.T, open func(t *testing.T) (imports.Store, Told)) {
	t.Run("a run stored as it starts, one holding an archive, listed newest first", func(t *testing.T) { s, _ := open(t); runs(t, s) })
	t.Run("a save writes all but the id, creation and problems", func(t *testing.T) { s, _ := open(t); saved(t, s) })
	t.Run("an upload that goes on", func(t *testing.T) { s, _ := open(t); uploading(t, s) })
	t.Run("problems once each, by line, gone with their run", func(t *testing.T) { s, _ := open(t); problems(t, s) })
	t.Run("objects keep their first target and outlive their run", func(t *testing.T) { s, _ := open(t); objects(t, s) })
	t.Run("what imports gave: kept once, paged by message, forgotten", func(t *testing.T) { s, _ := open(t); given(t, s) })
	t.Run("an erasure forgets an account's objects and a run's creator", func(t *testing.T) { s, _ := open(t); erased(t, s) })
	t.Run("the archives to clean up", func(t *testing.T) { s, _ := open(t); archives(t, s) })
	t.Run("told and queued only in a transaction, which keeps nothing when it fails", func(t *testing.T) { s, told := open(t); transactions(t, s, told) })
}

// at is when the contract's runs start, as PostgreSQL keeps times.
var at = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func newRun(state imports.State, archived bool) imports.Run {
	admin := uuid.NewV7()
	return imports.Run{ID: uuid.NewV7(), State: state, CreatedAt: at, UpdatedAt: at, CreatedBy: &admin, ArchiveSize: 10, Archived: archived}
}

func insert(t *testing.T, s imports.Store, rs ...imports.Run) {
	t.Helper()
	for _, r := range rs {
		if err := s.InsertRun(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
}

// uploading: only a run that uploads takes the time it went on.
func uploading(t *testing.T, s imports.Store) {
	r, later := newRun(imports.StateUploading, false), at.Add(time.Minute)
	insert(t, s, r)
	if err := s.Uploading(t.Context(), r.ID, later); err != nil {
		t.Fatal(err)
	}
	got, err := s.Run(t.Context(), r.ID)
	if err != nil || !got.UpdatedAt.Equal(later) || got.State != imports.StateUploading {
		t.Errorf("while it uploads: %+v, %v", got, err)
	}
	r.State = imports.StateAnalyzing
	if err := s.SaveRun(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]uuid.UUID{"read": r.ID, "gone": uuid.NewV7()} {
		if err := s.Uploading(t.Context(), id, later); !errors.Is(err, imports.ErrNotFound) {
			t.Errorf("a run that is %s: %v", name, err)
		}
	}
}

func runID(r imports.Run) uuid.UUID { return r.ID }

func ids(rs []imports.Run) []uuid.UUID {
	out := make([]uuid.UUID, len(rs))
	for i, r := range rs {
		out[i] = runID(r)
	}
	return out
}

func sameUser(a, b *uuid.UUID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func sameTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

// sameChoices compares the teams and bots a run found and the ones the
// admin chose.
func sameChoices(got, want imports.Run) bool {
	return slices.Equal(got.Teams, want.Teams) && slices.Equal(got.Bots, want.Bots) && got.Team == want.Team &&
		slices.Equal(got.ConfirmedBots, want.ConfirmedBots)
}

// sameStart compares what a run keeps of its start.
func sameStart(got, want imports.Run) bool {
	return got.ID == want.ID && got.State == want.State && got.Failure == want.Failure && got.CreatedAt.Equal(want.CreatedAt) &&
		got.UpdatedAt.Equal(want.UpdatedAt) && sameUser(got.CreatedBy, want.CreatedBy) && got.ArchiveSize == want.ArchiveSize && got.Archived == want.Archived
}

func runs(t *testing.T, s imports.Store) {
	ctx := t.Context()
	first := newRun(imports.StateAnalyzing, true)
	first.Failure, first.Team, first.Teams, first.LinesDone, first.Offset = imports.FailureVersion, "acme", []imports.Team{{Name: "acme"}}, 3, 9
	first.Counts, first.Problems = imports.Counts{Messages: 1}, []imports.Problem{{Line: 1, Reason: imports.SkipMalformed}}
	insert(t, s, first)
	got, err := s.Run(ctx, first.ID)
	if err != nil || !sameStart(got, first) || got.Team != "" || len(got.Teams) != 0 || got.LinesDone != 0 || got.Offset != 0 ||
		got.Counts != (imports.Counts{}) || len(got.Problems) != 0 || got.FinishedAt != nil {
		t.Errorf("as it starts: %+v, %v", got, err)
	}
	if err := s.InsertRun(ctx, newRun(imports.StateUploading, false)); !errors.Is(err, imports.ErrConflict) {
		t.Errorf("a second run uploading an archive: %v", err)
	}
	if err := s.InsertRun(ctx, newRun(imports.StateAnalyzing, true)); !errors.Is(err, imports.ErrConflict) {
		t.Errorf("a second run holding an archive: %v", err)
	}
	again := newRun(imports.StateReady, false)
	again.ID = first.ID
	if err := s.InsertRun(ctx, again); !errors.Is(err, imports.ErrConflict) {
		t.Errorf("a run's id twice: %v", err)
	}
	second, third := newRun(imports.StateDone, false), newRun(imports.StateFailed, false)
	insert(t, s, second, third)
	if list, err := s.Runs(ctx, uuid.Max(), 10); err != nil || !slices.Equal(ids(list), []uuid.UUID{third.ID, second.ID, first.ID}) {
		t.Errorf("newest first: %v, %v", ids(list), err)
	}
	if list, err := s.Runs(ctx, third.ID, 1); err != nil || !slices.Equal(ids(list), []uuid.UUID{second.ID}) {
		t.Errorf("one older than the newest: %v, %v", ids(list), err)
	}
	if _, err := s.Run(ctx, uuid.NewV7()); !errors.Is(err, imports.ErrNotFound) {
		t.Errorf("an unknown run: %v", err)
	}
	locked(t, s, first)
}

// locked reads a run for update in a transaction; an unknown one is not
// found.
func locked(t *testing.T, s imports.Store, r imports.Run) {
	t.Helper()
	err := s.InTx(t.Context(), func(ctx context.Context, tx imports.Store) error {
		if got, err := tx.RunForUpdate(ctx, r.ID); err != nil || !sameStart(got, r) {
			t.Errorf("for update: %+v, %v", got, err)
		}
		_, err := tx.RunForUpdate(ctx, uuid.NewV7())
		return err
	})
	if !errors.Is(err, imports.ErrNotFound) {
		t.Errorf("an unknown run for update: %v", err)
	}
}

func saved(t *testing.T, s imports.Store) {
	ctx := t.Context()
	r := newRun(imports.StateAnalyzing, true)
	insert(t, s, r)
	finished, admin := at.Add(2*time.Hour), uuid.NewV7()
	change := imports.Run{
		ID: r.ID, State: imports.StateFailed, Failure: imports.FailureExpired, CreatedAt: at.Add(time.Hour), UpdatedAt: at.Add(time.Minute),
		CreatedBy: &admin, FinishedAt: &finished, ArchiveSize: 20, JSONLSize: 30, JSONLCopied: true, Offset: 40,
		Teams: []imports.Team{{Name: "acme", DisplayName: "Acme"}}, Bots: []imports.Bot{{Username: "ci", DisplayName: "CI"}}, Team: "acme",
		ConfirmedBots: []string{"ci"}, LinesDone: 5, LinesTotal: 6, Counts: imports.Counts{Messages: 3, UnresolvedMentions: 1},
		Problems: []imports.Problem{{Line: 1, Reason: imports.SkipMalformed}},
	}
	if err := s.SaveRun(ctx, change); err != nil {
		t.Fatal(err)
	}
	got, err := s.Run(ctx, r.ID)
	want := change
	want.CreatedAt = r.CreatedAt
	if err != nil || !sameStart(got, want) || !sameTime(got.FinishedAt, &finished) || got.JSONLSize != 30 || !got.JSONLCopied || got.Offset != 40 ||
		!sameChoices(got, change) || got.LinesDone != 5 || got.LinesTotal != 6 || got.Counts != change.Counts || len(got.Problems) != 0 {
		t.Errorf("saved: %+v, %v", got, err)
	}
	if err := s.SaveRun(ctx, newRun(imports.StateReady, false)); !errors.Is(err, imports.ErrNotFound) {
		t.Errorf("a save of an unknown run: %v", err)
	}
	if err := s.DeleteRun(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRun(ctx, r.ID); !errors.Is(err, imports.ErrNotFound) {
		t.Errorf("a run deleted twice: %v", err)
	}
}

func problems(t *testing.T, s imports.Store) {
	ctx := t.Context()
	r, other := newRun(imports.StateAnalyzing, false), newRun(imports.StateAnalyzing, false)
	insert(t, s, r, other)
	ps := []imports.Problem{
		{Line: 9, Reason: imports.SkipMalformed}, {Line: 3, Reason: imports.SkipUnknownType}, {Line: 3, Reason: imports.SkipInvalid},
		{Line: 3, Reason: imports.SkipInvalid, Name: "@b"}, {Line: 3, Reason: imports.SkipInvalid, Name: "@a"}, {Line: 9, Reason: imports.SkipMalformed},
	}
	if n, err := s.AddProblems(ctx, r.ID, ps); err != nil || n != 5 {
		t.Errorf("added %d, %v; want each once", n, err)
	}
	if n, err := s.AddProblems(ctx, r.ID, ps[:2]); err != nil || n != 0 {
		t.Errorf("added again %d, %v", n, err)
	}
	if n, err := s.AddProblems(ctx, other.ID, ps[:1]); err != nil || n != 1 {
		t.Errorf("another run's %d, %v", n, err)
	}
	want := []imports.Problem{ps[2], ps[4], ps[3], ps[1]}
	if got, err := s.Problems(ctx, r.ID, 4); err != nil || !slices.Equal(got, want) {
		t.Errorf("by line, reason and name: %+v, %v", got, err)
	}
	if _, err := s.AddProblems(ctx, uuid.NewV7(), ps[:1]); err == nil {
		t.Error("a problem of an unknown run was stored")
	}
	if err := s.DeleteRun(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Problems(ctx, r.ID, 10); err != nil || len(got) != 0 {
		t.Errorf("a deleted run's: %+v, %v", got, err)
	}
	if got, _ := s.Problems(ctx, other.ID, 10); len(got) != 1 {
		t.Errorf("another run's after the deletion: %+v", got)
	}
}

func put(t *testing.T, s imports.Store, os ...imports.Object) {
	t.Helper()
	for _, o := range os {
		if err := s.PutObject(t.Context(), o); err != nil {
			t.Fatal(err)
		}
	}
}

func objects(t *testing.T, s imports.Store) {
	ctx := t.Context()
	r := newRun(imports.StateImporting, false)
	insert(t, s, r)
	ada, bob, general := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	o := func(ns, kind, key string, target uuid.UUID) imports.Object {
		return imports.Object{Namespace: ns, Kind: kind, Key: key, TargetID: target, RunID: r.ID}
	}
	put(t, s, o("mattermost/b", imports.KindPerson, "ada", ada), o("mattermost/a", imports.KindPerson, "bob", bob),
		o("mattermost/a", imports.KindPerson, "ada", ada), o("mattermost/a", imports.KindChannel, "general", general),
		o("mattermost/a", imports.KindPerson, "bob", ada), o("mattermost/a", imports.KindDirect, "ada,bob", ada))
	if m, err := s.Objects(ctx, "mattermost/a", imports.KindPerson, []string{"ada", "bob", "cy"}); err != nil ||
		!maps.Equal(m, map[string]uuid.UUID{"ada": ada, "bob": bob}) {
		t.Errorf("the first target of each key: %v, %v", m, err)
	}
	if got, err := s.Targets(ctx, "mattermost/a", []string{imports.KindPerson, imports.KindChannel}); err != nil ||
		!slices.Equal(got, slices.SortedFunc(slices.Values([]uuid.UUID{ada, bob, general}), uuid.UUID.Compare)) {
		t.Errorf("the targets by id: %v, %v", got, err)
	}
	if err := s.DeleteRun(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	of, err := s.ObjectsOf(ctx, ada)
	keys := make([]string, len(of))
	for i, x := range of {
		keys[i] = x.Namespace + " " + x.Kind + " " + x.Key
	}
	if err != nil || !slices.Equal(keys, []string{"mattermost/a direct ada,bob", "mattermost/a user ada", "mattermost/b user ada"}) || of[0].RunID != r.ID {
		t.Errorf("ada's, by namespace, kind and key, after their run went: %v, %v", keys, err)
	}
}

func byGiver(a, b imports.Given) int {
	return cmp.Or(a.MessageID.Compare(b.MessageID), a.UserID.Compare(b.UserID), cmp.Compare(a.What, b.What))
}

func givenTo(t *testing.T, s imports.Store, message uuid.UUID, want ...imports.Given) {
	t.Helper()
	got, err := s.GivenTo(t.Context(), message)
	slices.SortFunc(got, byGiver)
	slices.SortFunc(want, byGiver)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("given to %v: %+v, %v; want %+v", message, got, err, want)
	}
}

func given(t *testing.T, s imports.Store) {
	ctx := t.Context()
	run, rerun := uuid.NewV7(), uuid.NewV7()
	m1, m2, m3, ada, bob := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	first := []imports.Given{
		{MessageID: m1, UserID: ada, What: "👍", RunID: run},
		{MessageID: m1, UserID: bob, What: "ack", RunID: run},
		{MessageID: m2, UserID: ada, What: "🎉", RunID: run},
	}
	if err := s.PutGiven(ctx, first); err != nil {
		t.Fatal(err)
	}
	again := []imports.Given{
		{MessageID: m1, UserID: ada, What: "👍", RunID: rerun},
		{MessageID: m1, UserID: ada, What: "ack", RunID: rerun},
		{MessageID: m3, UserID: bob, What: "ack", RunID: rerun},
	}
	if err := errors.Join(s.PutGiven(ctx, again), s.PutGiven(ctx, nil)); err != nil {
		t.Fatal(err)
	}
	givenTo(t, s, m1, first[0], first[1], again[1])
	if got, err := s.GivenMessages(ctx, uuid.UUID{}, 10); err != nil || !slices.Equal(got, []uuid.UUID{m1, m2, m3}) {
		t.Errorf("the messages, once each: %v, %v", got, err)
	}
	if got, err := s.GivenMessages(ctx, m1, 1); err != nil || !slices.Equal(got, []uuid.UUID{m2}) {
		t.Errorf("one after the first: %v, %v", got, err)
	}
	if err := s.ForgetGiven(ctx, []uuid.UUID{m2, uuid.NewV7()}); err != nil {
		t.Fatal(err)
	}
	if err := s.ForgetTarget(ctx, bob); err != nil {
		t.Fatal(err)
	}
	givenTo(t, s, m1, first[0], again[1])
	givenTo(t, s, m2)
	if got, _ := s.GivenMessages(ctx, uuid.UUID{}, 10); !slices.Equal(got, []uuid.UUID{m1}) {
		t.Errorf("after forgetting a message and bob: %v", got)
	}
}

func erased(t *testing.T, s imports.Store) {
	ctx := t.Context()
	r, other := newRun(imports.StateDone, false), newRun(imports.StateDone, false)
	insert(t, s, r, other)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	put(t, s, imports.Object{Namespace: "n", Kind: imports.KindPerson, Key: "ada", TargetID: ada, RunID: r.ID},
		imports.Object{Namespace: "n", Kind: imports.KindPerson, Key: "bob", TargetID: bob, RunID: r.ID})
	if err := errors.Join(s.ForgetTarget(ctx, ada), s.ForgetCreator(ctx, *r.CreatedBy)); err != nil {
		t.Fatal(err)
	}
	if of, err := s.ObjectsOf(ctx, ada); err != nil || len(of) != 0 {
		t.Errorf("an erased account's objects: %+v, %v", of, err)
	}
	if m, _ := s.Objects(ctx, "n", imports.KindPerson, []string{"ada", "bob"}); !maps.Equal(m, map[string]uuid.UUID{"bob": bob}) {
		t.Errorf("objects after ada's erasure: %v", m)
	}
	if got, err := s.Run(ctx, r.ID); err != nil || got.CreatedBy != nil {
		t.Errorf("a run of an erased creator: %+v, %v", got, err)
	}
	if got, _ := s.Run(ctx, other.ID); !sameUser(got.CreatedBy, other.CreatedBy) {
		t.Errorf("another creator's run: %+v", got)
	}
}

func archives(t *testing.T, s imports.Store) {
	ctx := t.Context()
	kept, done, plain := newRun(imports.StateAnalyzing, true), newRun(imports.StateDone, false), newRun(imports.StateReady, false)
	insert(t, s, kept, done, plain)
	before := func(when time.Time, want ...uuid.UUID) {
		t.Helper()
		if got, err := s.ArchivesBefore(ctx, when); err != nil || !slices.Equal(ids(got), want) {
			t.Errorf("archives changed before %v: %v, %v; want %v", when, ids(got), err, want)
		}
	}
	before(at.Add(time.Minute), kept.ID)
	before(at)
	kept.State = imports.StateDone
	if err := s.SaveRun(ctx, kept); err != nil {
		t.Fatal(err)
	}
	before(at.Add(time.Minute))
}

func transactions(t *testing.T, s imports.Store, told Told) {
	ctx := t.Context()
	r := newRun(imports.StateAnalyzing, true)
	if err := s.Updated(ctx, r.ID); err == nil {
		t.Error("told outside a transaction; it would go out with no change")
	}
	if err := s.Enqueue(ctx, r.ID); err == nil {
		t.Error("queued outside a transaction; the step would run with no change")
	}
	err := s.InTx(ctx, func(ctx context.Context, tx imports.Store) error {
		return errors.Join(tx.InsertRun(ctx, r), tx.Enqueue(ctx, r.ID), tx.Updated(ctx, r.ID))
	})
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	lost := newRun(imports.StateReady, false)
	err = s.InTx(ctx, func(ctx context.Context, tx imports.Store) error {
		if err := errors.Join(tx.InsertRun(ctx, lost), tx.Updated(ctx, lost.ID), tx.DeleteRun(ctx, r.ID)); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.Run(ctx, lost.ID); !errors.Is(err, imports.ErrNotFound) {
		t.Errorf("the failed transaction's run: %v", err)
	}
	if _, err := s.Run(ctx, r.ID); err != nil {
		t.Errorf("the run the failed transaction deleted: %v", err)
	}
	if updated, queued := told(); updated != 1 || queued != 1 {
		t.Errorf("told %d and queued %d, want the committed transaction's one each", updated, queued)
	}
}
