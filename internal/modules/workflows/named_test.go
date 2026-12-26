// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A rename counts no version, so a change made on a workflow's name names
// it; and who may not see a person's own workflow learns only that it is
// there, from inside the server.
func TestAChangeMayNameTheNameItReplaces(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	was := created.Name
	renamed, err := w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: created.Version, Name: new("Ours")})
	if err != nil || renamed.Version != created.Version {
		t.Fatalf("renamed: %+v %v", renamed, err)
	}
	_, err = w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: created.Version, Named: &was, Name: new("Late")})
	if !errors.Is(err, workflows.ErrStale) {
		t.Errorf("on the name before: %v", err)
	}
	for id, want := range map[uuid.UUID]bool{created.ID: true, uuid.NewV7(): false} {
		there, err := w.s.Exists(t.Context(), id)
		if err != nil || there != want {
			t.Errorf("there %v, want %v: %v", there, want, err)
		}
	}
}
