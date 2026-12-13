// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

func availability(t *testing.T, w *world, r connectors.Run, asker uuid.UUID, id uuid.UUID) connectors.Available {
	t.Helper()
	all, err := w.service.Available(t.Context(), r, asker)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range all {
		if a.Server.ID == id {
			return a
		}
	}
	t.Fatalf("%v is not in the catalog", id)
	return connectors.Available{}
}

// What an assistant can do names only the asker's own accounts, never
// another person's or a token, and says why a connector is not used: not
// connected, limited by the assistant's owner, turned off, or a remote
// server nobody bound.
func TestTheCatalogAsARunFindsItShowsOnlyTheAskersOwnAccounts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g, srv := w.withGoogle()
	bob, bobID := session(identity.RoleMember)
	w.connectGoogle(w.ada, g, srv, "ada@example.org", "calendar")
	w.connectGoogle(bob, g, srv, "bob@example.org", "drive")
	run := connectors.Run{AssistantID: uuid.NewV7(), PersonID: w.adaID}
	a := availability(t, w, run, w.adaID, srv.ID)
	if a.Availability != connectors.AvailableActive || len(a.Mine) != 1 || a.Mine[0].Account != "ada@example.org" || a.Mine[0].Sealed != nil {
		t.Errorf("Ada's view %+v", a)
	}
	a = availability(t, w, connectors.Run{AssistantID: run.AssistantID, PersonID: bobID}, bobID, srv.ID)
	if len(a.Mine) != 1 || a.Mine[0].Account != "bob@example.org" {
		t.Errorf("Bob's view %+v", a)
	}
	if a := availability(t, w, run, uuid.NewV7(), srv.ID); a.Availability != connectors.AvailableNotConnected || len(a.Mine) != 0 {
		t.Errorf("someone who connected nothing: %+v", a)
	}
	limited := run
	limited.Limited, limited.Only = true, []uuid.UUID{w.server.ID}
	if a := availability(t, w, limited, w.adaID, srv.ID); a.Availability != connectors.AvailableRestricted || len(a.Mine) != 0 {
		t.Errorf("limited to another connector: %+v", a)
	}
	if a := availability(t, w, run, w.adaID, w.server.ID); a.Availability != connectors.AvailableNotBound {
		t.Errorf("a remote server nobody bound: %+v", a)
	}
	if _, err := w.service.UpdateServer(w.admin, srv.ID, connectors.ServerChange{Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	if a := availability(t, w, run, w.adaID, srv.ID); a.Availability != connectors.AvailableDisabled || len(a.Mine) != 0 {
		t.Errorf("turned off: %+v", a)
	}
}
