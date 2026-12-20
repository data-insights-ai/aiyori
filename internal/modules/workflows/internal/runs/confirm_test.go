// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// key is a context of a member's API key.
func key(userID uuid.UUID) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: userID, Role: identity.RoleMember, KeyID: uuid.NewV7()})
}

// confirmNotices are the notices that ask to confirm a workflow's calls.
func (w *world) confirmNotices() []uuid.UUID {
	var to []uuid.UUID
	for _, n := range w.store.Notices() {
		for _, r := range n.Recipients {
			if r.Source == workflows.SourceWorkflowConfirm {
				to = append(to, r.UserID)
			}
		}
	}
	return to
}

// A version an API key wrote asks its owner to confirm its calls once,
// however many of its runs wait; the runs wait on.
func TestAnUnconfirmedVersionAsksItsOwnerOnce(t *testing.T) {
	w := newWorld(t)
	wf, err := w.defs.Create(key(w.owner), workflows.Request{
		Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Tickets", Definition: []byte(ticketFlow),
	})
	if err != nil {
		t.Fatal(err)
	}
	w.received(wf, `{"ticket":"1"}`)
	w.received(wf, `{"ticket":"2"}`)
	asked := w.confirmNotices()
	if len(asked) == 0 || asked[0] != w.owner {
		t.Fatalf("asked %v", asked)
	}
	for _, n := range w.store.Notices() {
		if n.Recipients[0].Source == workflows.SourceWorkflowConfirm && (n.ID != w.store.Notices()[0].ID || n.ChannelID != w.channel) {
			t.Errorf("a second request or another channel: %+v", n)
		}
	}
	list, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != 2 || list[0].State != workflows.RunWaiting || list[1].State != workflows.RunWaiting {
		t.Errorf("runs %+v, %v", list, err)
	}
	if calls := w.integrations.Calls(); len(calls) != 0 {
		t.Errorf("calls %+v", calls)
	}
}

// Only the admin who enabled a workspace workflow's version confirms its
// calls, and their yes counts only while they are an admin.
func TestOnlyTheEnablingAdminConfirmsAWorkspaceWorkflow(t *testing.T) {
	w := newWorld(t)
	other := uuid.NewV7()
	w.accounts.admins = map[uuid.UUID]bool{w.admin: true, other: true}
	session := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleAdmin})
	}
	// Writing it in a session is the admin's confirmation.
	wf, err := w.defs.Create(session(w.admin), workflows.Request{
		Scope: workflows.ScopeWorkspace, LabelID: w.customer, Name: "Tickets", Definition: []byte(ticketFlow),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.defs.Confirm(session(other), wf.ID)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("another admin confirmed: %v", err)
	}
	confirmed, err := w.defs.Confirmed(context.Background(), wf, wf.Version)
	if err != nil || !confirmed {
		t.Fatalf("confirmed %v, %v", confirmed, err)
	}
	delete(w.accounts.admins, w.admin)
	confirmed, err = w.defs.Confirmed(context.Background(), wf, wf.Version)
	if err != nil || confirmed {
		t.Errorf("a former admin's yes still counts: %v, %v", confirmed, err)
	}
}

// Enabling a workspace workflow again makes that admin its enabler,
// recorded with the change: from then on only their yes counts.
func TestAnotherAdminWhoEnablesAWorkspaceWorkflowConfirmsIt(t *testing.T) {
	w := newWorld(t)
	other := uuid.NewV7()
	w.accounts.admins = map[uuid.UUID]bool{w.admin: true, other: true}
	session := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleAdmin})
	}
	wf, err := w.defs.Create(session(w.admin), workflows.Request{
		Scope: workflows.ScopeWorkspace, LabelID: w.customer, Name: "Tickets", Definition: []byte(ticketFlow),
	})
	if err != nil {
		t.Fatal(err)
	}
	on := true
	wf, err = w.defs.Update(session(other), wf.ID, workflows.Change{Version: wf.Version, Enabled: &on})
	if err != nil {
		t.Fatal(err)
	}
	confirmer, err := w.defs.Confirmer(context.Background(), wf, wf.Version)
	if err != nil || confirmer != other {
		t.Fatalf("confirmer %v, %v", confirmer, err)
	}
	_, err = w.defs.Confirm(session(w.admin), wf.ID)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("the admin who no longer enabled it confirmed: %v", err)
	}
	confirmed, err := w.defs.Confirmed(context.Background(), wf, wf.Version)
	if err != nil || !confirmed {
		t.Errorf("the enabling admin's session confirmed it: %v, %v", confirmed, err)
	}
}
