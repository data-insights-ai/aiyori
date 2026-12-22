// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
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
	_, err = w.defs.Confirm(session(other), wf.ID, &wf.Version)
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
	_, err = w.defs.Confirm(session(w.admin), wf.ID, &wf.Version)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("the admin who no longer enabled it confirmed: %v", err)
	}
	confirmed, err := w.defs.Confirmed(context.Background(), wf, wf.Version)
	if err != nil || !confirmed {
		t.Errorf("the enabling admin's session confirmed it: %v, %v", confirmed, err)
	}
}

// A version that waits to be confirmed waits for its owner in Waiting
// for you, once, told live, for nobody else; confirming it, in a session,
// takes it from there and tells them again.
func TestAnUnconfirmedVersionWaitsForItsOwnerUntilConfirmed(t *testing.T) {
	w := newWorld(t)
	wf, err := w.defs.Create(key(w.owner), workflows.Request{
		Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Tickets", Definition: []byte(ticketFlow),
	})
	if err != nil {
		t.Fatal(err)
	}
	w.received(wf, `{"ticket":"1"}`)
	w.received(wf, `{"ticket":"2"}`)
	waits, err := w.defs.Unconfirming(w.as(w.owner), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(waits) != 1 || waits[0].WorkflowID != wf.ID || waits[0].Version != wf.Version || waits[0].Name != "Tickets" ||
		waits[0].ChannelID != w.channel || !slices.Equal(w.store.Told, []uuid.UUID{w.owner}) {
		t.Fatalf("what waits for the owner: %+v, %v, told %v", waits, err, w.store.Told)
	}
	one, err := w.defs.UnconfirmedOne(w.as(w.owner), waits[0].ID)
	if err != nil || one.ID != waits[0].ID {
		t.Errorf("one: %+v, %v", one, err)
	}
	if others, err := w.defs.Unconfirming(w.as(w.member), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10); err != nil || len(others) != 0 {
		t.Errorf("what waits for a member: %+v, %v", others, err)
	}
	if _, err := w.defs.UnconfirmedOne(w.as(w.member), waits[0].ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a member reads the owner's: %v", err)
	}
	if _, err := w.defs.Confirm(w.as(w.owner), wf.ID, &wf.Version); err != nil {
		t.Fatal(err)
	}
	waits, err = w.defs.Unconfirming(w.as(w.owner), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(waits) != 0 || len(w.store.Told) != 2 {
		t.Errorf("after the confirmation: %+v, %v, told %v", waits, err, w.store.Told)
	}
}

// A workspace workflow's version waits only for the admin who enabled it,
// and only while they are an admin.
func TestAnUnconfirmedWorkspaceVersionWaitsForItsEnablingAdmin(t *testing.T) {
	w := newWorld(t)
	other := uuid.NewV7()
	w.accounts.admins = map[uuid.UUID]bool{w.admin: true, other: true}
	wf := w.workspace(ticketFlow)
	// A second version, stored as an admin's key stores it: with its
	// enabler, unconfirmed.
	next := wf
	next.Version, next.UpdatedAt = 2, w.now
	if err := w.store.Update(t.Context(), next, wf, true, w.admin, workflows.Event{WorkflowID: wf.ID, Enables: true}); err != nil {
		t.Fatal(err)
	}
	wf = next
	w.received(wf, `{"ticket":"1"}`)
	session := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleAdmin})
	}
	waits, err := w.defs.Unconfirming(session(w.admin), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(waits) != 1 || waits[0].ChannelID != (uuid.UUID{}) {
		t.Fatalf("what waits for the enabling admin: %+v, %v", waits, err)
	}
	if others, err := w.defs.Unconfirming(session(other), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10); err != nil || len(others) != 0 {
		t.Errorf("what waits for another admin: %+v, %v", others, err)
	}
	delete(w.accounts.admins, w.admin)
	waits, err = w.defs.Unconfirming(session(w.admin), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(waits) != 0 {
		t.Errorf("what waits for a former admin: %+v, %v", waits, err)
	}
}
