// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templatestest

import (
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/templates"
)

// WrittenStore is a store of written templates with the erasure of a
// person.
type WrittenStore interface {
	templates.Store
	ErasePerson(ctx context.Context, person uuid.UUID) error
}

// WrittenContract is what every store of written templates and the policy
// holds, as StoreContract is for the applied ones.
func WrittenContract(t *testing.T, open func(t *testing.T) WrittenStore) {
	t.Run("a written template reads back, changes once per version and goes", func(t *testing.T) { writtenOnce(t, open(t)) })
	t.Run("each sees their own and the workspace's, newest first", func(t *testing.T) { writtenVisible(t, open(t)) })
	t.Run("a limit counts its author's or the workspace's", func(t *testing.T) { writtenLimits(t, open(t)) })
	t.Run("erasing an author leaves the workspace's without them", func(t *testing.T) { writtenErased(t, open(t)) })
	t.Run("the policy is the default until it is set, once per version", func(t *testing.T) { policySet(t, open(t)) })
}

func writtenBy(author uuid.UUID, scope templates.Scope) templates.Written {
	return templates.Written{
		ID: uuid.NewV7(), Scope: scope, AuthorID: author, Version: 1, Texts: map[string]templates.Texts{"en": {Title: "Standup", Summary: "Asks"}},
		Definition: []byte(`{"id":"standup"}`), CreatedAt: at, UpdatedAt: at,
	}
}

func insertWritten(t *testing.T, s templates.Store, all ...templates.Written) {
	t.Helper()
	for _, w := range all {
		if err := s.InsertWritten(t.Context(), w, templates.DefaultLimits, templates.ChangedEvent{TemplateID: w.ID}); err != nil {
			t.Fatal(err)
		}
	}
}

func writtenOnce(t *testing.T, s WrittenStore) {
	w := writtenBy(uuid.NewV7(), templates.ScopePerson)
	insertWritten(t, s, w)
	next, ev := w, templates.ChangedEvent{TemplateID: w.ID}
	next.Version, next.Scope, next.UpdatedAt = 2, templates.ScopeWorkspace, at.Add(time.Hour)
	next.Definition = []byte(`{"id":"retro"}`)
	next.Texts = map[string]templates.Texts{"de": {Title: "Rückblick", Parameters: map[string]string{"channel": "Kanal"}}}
	if err := s.UpdateWritten(t.Context(), next, 1, true, templates.DefaultLimits, ev); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateWritten(t.Context(), next, 1, false, templates.DefaultLimits, ev); !errors.Is(err, templates.ErrVersion) {
		t.Errorf("version 1 changed twice: %v", err)
	}
	got, err := s.Written(t.Context(), w.ID)
	if err != nil || got.Version != 2 || got.Scope != next.Scope || got.AuthorID != w.AuthorID || !reflect.DeepEqual(got.Texts, next.Texts) ||
		!sameJSON(t, got.Definition, next.Definition) || !got.CreatedAt.Equal(at) || !got.UpdatedAt.Equal(next.UpdatedAt) {
		t.Errorf("read %+v, %v", got, err)
	}
	if err := s.DeleteWritten(t.Context(), w.ID, 1, ev); !errors.Is(err, templates.ErrVersion) {
		t.Errorf("deleted at an old version: %v", err)
	}
	if err := s.DeleteWritten(t.Context(), w.ID, 2, ev); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWritten(t.Context(), w.ID, 2, ev); !errors.Is(err, templates.ErrVersion) {
		t.Errorf("deleted twice: %v", err)
	}
	if _, err := s.Written(t.Context(), w.ID); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("read once deleted: %v", err)
	}
}

// sameJSON compares by value: the database writes JSON its own way.
func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if err := errors.Join(json.Unmarshal(a, &x), json.Unmarshal(b, &y)); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(x, y)
}

func writtenVisible(t *testing.T, s WrittenStore) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	own, all, other := writtenBy(ada, templates.ScopePerson), writtenBy(bob, templates.ScopeWorkspace), writtenBy(bob, templates.ScopePerson)
	insertWritten(t, s, own, all, other)
	got, err := s.VisibleWritten(t.Context(), ada, uuid.UUID{}, 10)
	if err != nil || len(got) != 2 || got[0].ID != all.ID || got[1].ID != own.ID || got[0].Texts["en"].Title != "Standup" {
		t.Errorf("ada %+v, %v", got, err)
	}
	got, err = s.VisibleWritten(t.Context(), ada, all.ID, 1)
	if err != nil || len(got) != 1 || got[0].ID != own.ID {
		t.Errorf("the next page %+v, %v", got, err)
	}
	got, err = s.WrittenBy(t.Context(), bob)
	if err != nil || len(got) != 2 || len(got[0].Definition) == 0 {
		t.Errorf("bob wrote %+v, %v", got, err)
	}
}

func writtenLimits(t *testing.T, s WrittenStore) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	own := writtenBy(ada, templates.ScopePerson)
	insertWritten(t, s, own, writtenBy(ada, templates.ScopeWorkspace))
	ev := templates.ChangedEvent{}
	limits := func(person, workspace int) templates.Limits {
		return templates.Limits{PerPerson: person, Workspace: workspace}
	}
	if err := s.InsertWritten(t.Context(), writtenBy(ada, templates.ScopePerson), limits(2, 9), ev); !errors.Is(err, templates.ErrLimit) {
		t.Errorf("a third of ada's: %v", err)
	}
	if err := s.InsertWritten(t.Context(), writtenBy(bob, templates.ScopeWorkspace), limits(9, 1), ev); !errors.Is(err, templates.ErrLimit) {
		t.Errorf("a second of the workspace: %v", err)
	}
	if err := s.InsertWritten(t.Context(), writtenBy(bob, templates.ScopePerson), limits(1, 1), ev); err != nil {
		t.Errorf("bob's first: %v", err)
	}
	own.Scope, own.Version = templates.ScopeWorkspace, 2
	if err := s.UpdateWritten(t.Context(), own, 1, true, limits(1, 1), ev); !errors.Is(err, templates.ErrLimit) {
		t.Errorf("published past the limit: %v", err)
	}
	if err := s.UpdateWritten(t.Context(), own, 1, true, limits(1, 2), ev); err != nil {
		t.Errorf("published within it: %v", err)
	}
}

func writtenErased(t *testing.T, s WrittenStore) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	own, all, other := writtenBy(ada, templates.ScopePerson), writtenBy(ada, templates.ScopeWorkspace), writtenBy(bob, templates.ScopePerson)
	insertWritten(t, s, own, all, other)
	p := templates.DefaultPolicy()
	p.Version, p.UpdatedBy, p.UpdatedAt = 1, ada, at
	if err := s.SetPolicy(t.Context(), p, 0, templates.ChangedEvent{}); err != nil {
		t.Fatal(err)
	}
	if err := s.ErasePerson(t.Context(), ada); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Written(t.Context(), own.ID); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("ada's own: %v", err)
	}
	got, err := s.Written(t.Context(), all.ID)
	if err != nil || got.AuthorID != (uuid.UUID{}) {
		t.Errorf("the workspace's %+v, %v", got, err)
	}
	if _, err := s.Written(t.Context(), other.ID); err != nil {
		t.Errorf("bob's: %v", err)
	}
	p, err = s.Policy(t.Context())
	if err != nil || p.Version != 1 || p.UpdatedBy != (uuid.UUID{}) {
		t.Errorf("the policy %+v, %v", p, err)
	}
}

func policySet(t *testing.T, s WrittenStore) {
	p, err := s.Policy(t.Context())
	if err != nil || !reflect.DeepEqual(p, templates.DefaultPolicy()) {
		t.Fatalf("unset %+v, %v", p, err)
	}
	p.Version, p.Apply, p.Hidden, p.UpdatedBy, p.UpdatedAt = 1, templates.Admins, []string{"dashboard"}, uuid.NewV7(), at
	p.Limits = templates.Limits{PerPerson: 1, Workspace: 2, DefinitionBytes: 3, Parts: 4, Channels: 5}
	ev := templates.ChangedEvent{}
	for from := range 2 {
		p.Version = from + 1
		if err := s.SetPolicy(t.Context(), p, from, ev); err != nil {
			t.Fatal(err)
		}
		if err := s.SetPolicy(t.Context(), p, from, ev); !errors.Is(err, templates.ErrVersion) {
			t.Errorf("version %d set twice: %v", from, err)
		}
	}
	none := p
	none.Version, none.Hidden = 3, nil
	if err := s.SetPolicy(t.Context(), none, 2, ev); err != nil {
		t.Errorf("hiding nothing: %v", err)
	}
	p.Version = 4
	if err := s.SetPolicy(t.Context(), p, 3, ev); err != nil {
		t.Fatal(err)
	}
	got, err := s.Policy(t.Context())
	if err != nil || !got.UpdatedAt.Equal(at) {
		t.Fatalf("read %+v, %v", got, err)
	}
	got.UpdatedAt = p.UpdatedAt
	if !reflect.DeepEqual(got, p) {
		t.Errorf("read %+v, not %+v", got, p)
	}
}
