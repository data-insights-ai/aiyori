// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// versioned is a document whose versions the contract keeps.
type versioned struct {
	t  *testing.T
	s  documents.Store
	id uuid.UUID
}

// due reports whether the store lists the document as unsaved.
func (v versioned) due(quietSince time.Time, many int) bool {
	v.t.Helper()
	return v.dueAt(quietSince, many, 1<<20)
}

func (v versioned) dueAt(quietSince time.Time, many, bytes int) bool {
	v.t.Helper()
	got, err := v.s.Unsaved(v.t.Context(), quietSince, many, bytes, 5)
	if err != nil {
		v.t.Fatal(err)
	}
	return slices.Contains(got, v.id)
}

// keep keeps text as a version; false when it was looked at already.
func (v versioned) keep(version, after int, text string) bool {
	v.t.Helper()
	first := false
	err := v.s.InTx(v.t.Context(), func(ctx context.Context, tx documents.Store) error {
		var err error
		if first, err = tx.MarkSaved(ctx, v.id, version); err != nil || !first {
			return err
		}
		return tx.InsertVersion(ctx, documents.Version{DocumentID: v.id, Version: version, At: at}, state(text), after)
	})
	if err != nil {
		v.t.Fatal(err)
	}
	return first
}

func holdsVersions(t *testing.T, s documents.Store) {
	ctx, ada, ben, d := t.Context(), uuid.NewV7(), uuid.NewV7(), document(uuid.NewV7(), uuid.NewV7())
	if err := insert(ctx, t, s, d, 5); err != nil {
		t.Fatal(err)
	}
	v := versioned{t, s, d.ID}
	if v.due(at, 1) {
		t.Error("a document nobody changed is due")
	}
	appended(ctx, t, s, d.ID, ada, uuid.NewV7(), 1)
	appended(ctx, t, s, d.ID, ben, uuid.NewV7(), 2)
	by, err := s.Wrote(ctx, d.ID, 1, "stepType")
	none, noErr := s.Wrote(ctx, d.ID, 0, "written nowhere")
	if err != nil || noErr != nil || by != ben || none != (uuid.UUID{}) {
		t.Errorf("wrote: %v %v %v %v", by, err, none, noErr)
	}
	if !v.due(at, 9) || !v.due(at.Add(-time.Second), 2) || v.due(at.Add(-time.Second), 3) {
		t.Error("due once quiet or once there are many commits, and only then")
	}
	if early := at.Add(-time.Second); !v.dueAt(early, 9, 20) || v.dueAt(early, 9, 1000) {
		t.Error("due once the commits are large, and only then")
	}
	if !v.keep(2, 0, "two") || v.keep(2, 0, "again") || v.due(at, 1) {
		t.Error("a version is kept once, and the document is not due then")
	}
	appended(ctx, t, s, d.ID, ada, uuid.NewV7(), 3)
	if v.dueAt(at.Add(-time.Second), 9, 1000) {
		t.Error("the commits of a kept version count for the next")
	}
	if !v.keep(3, 2, "three") {
		t.Error("the next version is not kept")
	}
	readsVersions(t, s, d.ID, ada, ben)
}

// A commit keeps the run it came from, and the causes of a range are each
// there once, a person's as the zero one.
func holdsCauses(t *testing.T, s documents.Store) {
	ctx, by, d := t.Context(), uuid.NewV7(), document(uuid.NewV7(), uuid.NewV7())
	if err := insert(ctx, t, s, d, 5); err != nil {
		t.Fatal(err)
	}
	run := documents.Cause{WorkflowID: uuid.NewV7(), RunDepth: 2}
	first := documents.Cause{WorkflowID: run.WorkflowID}
	for i, cause := range []documents.Cause{{}, first, run, run, {}} {
		c := documents.Commit{DocumentID: d.ID, Version: i + 1, Ref: uuid.NewV7(), Steps: jsontext.Value(`[]`), By: by, At: at, Cause: cause}
		err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error {
			_, err := tx.Append(ctx, c, state("changed"))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.CommitByRef(ctx, d.ID, c.Ref)
		if err != nil || got.Cause != cause {
			t.Errorf("commit %d came from %+v, %v; want %+v", c.Version, got.Cause, err, cause)
		}
	}
	for _, c := range []struct {
		after, upTo int
		want        []documents.Cause
	}{{0, 1, []documents.Cause{{}}}, {2, 4, []documents.Cause{run}}, {0, 5, []documents.Cause{{}, first, run}}, {5, 5, nil}} {
		got, err := s.Causes(ctx, d.ID, c.after, c.upTo)
		if err != nil || len(got) != len(c.want) || slices.ContainsFunc(c.want, func(w documents.Cause) bool { return !slices.Contains(got, w) }) {
			t.Errorf("causes after %d up to %d: %+v %v, want %+v", c.after, c.upTo, got, err, c.want)
		}
	}
}

func readsVersions(t *testing.T, s documents.Store, id, ada, ben uuid.UUID) {
	ctx := t.Context()
	both := []uuid.UUID{ada, ben}
	slices.SortFunc(both, uuid.UUID.Compare)
	all, err := s.Versions(ctx, id, 0, 5)
	if err != nil || len(all) != 2 || all[0].Version != 3 || !slices.Equal(all[0].Authors, []uuid.UUID{ada}) ||
		!slices.Equal(all[1].Authors, both) || !all[1].At.Equal(at) {
		t.Errorf("versions: %+v %v", all, err)
	}
	older, err := s.Versions(ctx, id, 3, 5)
	if err != nil || len(older) != 1 || older[0].Version != 2 {
		t.Errorf("before version 3: %+v %v", older, err)
	}
	two, st, err := s.VersionState(ctx, id, 2)
	if err != nil || two.Version != 2 || st.Schema != 1 || string(st.Tree) != string(state("two").Tree) {
		t.Errorf("version 2: %+v %s %v", two, st.Tree, err)
	}
	if _, _, err := s.VersionState(ctx, id, 1); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("a version not kept: %v", err)
	}
	if err := s.ErasePerson(ctx, ada); err != nil {
		t.Fatal(err)
	}
	all, err = s.Versions(ctx, id, 0, 5)
	if err != nil || len(all[0].Authors) != 0 || !slices.Equal(all[1].Authors, []uuid.UUID{ben}) {
		t.Errorf("after an erasure: %+v %v", all, err)
	}
}
