// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// ownTickets is ticketFlow as a person's own workflow, whose post names
// its place, as theirs must.
func (w *world) ownTickets() string {
	return strings.Replace(ticketFlow, `"kind":"post",`, `"kind":"post","place":"`+w.channel.String()+`",`, 1)
}

// A person's own workflow hears its webhook and calls out as its person:
// the run is theirs, the call never reaches an internal host, and its
// post is the person's, marked as the workflow's.
func TestAPersonsWorkflowHearsAWebhookAndCallsOut(t *testing.T) {
	w := newWorld(t)
	wf := w.own(w.ownTickets())
	w.received(wf, `{"ticket":"42"}`)
	calls := w.integrations.Calls()
	if len(calls) != 1 || calls[0].URL != "https://erp.example.org/tickets" || calls[0].Privileged {
		t.Fatalf("calls %+v", calls)
	}
	w.integrations.Settle(calls[0].ID, integrations.CallOutcome{Delivered: true, StatusCode: 201, Answer: []byte(`{"id":"T-1"}`)})
	if err := w.runs.Delivered(context.Background(), calls[0].ID); err != nil {
		t.Fatal(err)
	}
	w.work()
	run := w.onlyRun(wf)
	posts := w.chat.posted()
	if run.State != workflows.RunSucceeded || run.PersonID != w.owner || len(posts) != 1 ||
		posts[0].author != w.owner || posts[0].automation == nil || posts[0].text != "201 T-1" {
		t.Errorf("run %s %s, posts %+v", run.State, run.Error, posts)
	}
}

// A person's own workflow never names a host admins listed as internal,
// not even an admin's: it acts as the person alone.
func TestAPersonsWorkflowNeverReachesAnInternalHost(t *testing.T) {
	w := newWorld(t)
	// The owner is an admin here.
	w.accounts.admins = map[uuid.UUID]bool{w.owner: true}
	admin := identity.Principal{UserID: w.owner, Role: identity.RoleAdmin}
	def := strings.ReplaceAll(w.ownTickets(), "https://erp.example.org/tickets", "http://erp.internal:8080/tickets")
	asAdmin := identity.WithPrincipal(context.Background(), admin)
	_, err := w.defs.Create(asAdmin, workflows.Request{Scope: workflows.ScopePerson, Name: "Internal", Definition: []byte(def)})
	var invalid *workflows.Invalid
	if !errors.As(err, &invalid) || !slices.ContainsFunc(invalid.Problems, func(p workflows.Problem) bool {
		return p.Path == "/definition/steps/0/url" && p.Code == "internalHost"
	}) {
		t.Errorf("an admin's own workflow named an internal host: %v", err)
	}
	if workflows.Privileged(workflows.Workflow{Scope: workflows.ScopePerson, OwnerID: w.owner}, admin) {
		t.Error("an admin's own workflow is privileged")
	}
	wf := w.own(w.ownTickets())
	privileged, err := w.defs.PrivilegedNow(context.Background(), wf.ID)
	if err != nil || privileged {
		t.Errorf("a retry of a person's call is privileged: %v, %v", privileged, err)
	}
}

// A version of a person's own workflow an API key saved waits for that
// person alone, in Waiting for you, until they confirm it in a session.
func TestAPersonConfirmsTheCallsOfTheirOwnWorkflow(t *testing.T) {
	w := newWorld(t)
	w.accounts.admins = map[uuid.UUID]bool{w.admin: true}
	wf, err := w.defs.Create(key(w.owner), workflows.Request{Scope: workflows.ScopePerson, Name: "Mine", Definition: []byte(w.ownTickets())})
	if err != nil {
		t.Fatal(err)
	}
	w.received(wf, `{"ticket":"1"}`)
	if calls := w.integrations.Calls(); len(calls) != 0 || w.onlyRun(wf).State != workflows.RunWaiting {
		t.Fatalf("an unconfirmed version called: %+v", calls)
	}
	waits, err := w.defs.Unconfirming(w.as(w.owner), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(waits) != 1 || waits[0].Scope != workflows.ScopePerson || waits[0].ChannelID != (uuid.UUID{}) {
		t.Fatalf("what waits for the person: %+v, %v", waits, err)
	}
	if others, err := w.defs.Unconfirming(w.as(w.admin), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10); err != nil || len(others) != 0 {
		t.Errorf("what waits for an admin: %+v, %v", others, err)
	}
	if _, err := w.defs.Confirm(w.as(w.admin), wf.ID, &wf.Version); err == nil {
		t.Error("an admin confirmed a person's own workflow")
	}
	if _, err := w.defs.Confirm(key(w.owner), wf.ID, &wf.Version); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a key confirmed: %v", err)
	}
	if _, err := w.defs.Confirm(w.as(w.owner), wf.ID, &wf.Version); err != nil {
		t.Fatal(err)
	}
	w.work()
	if calls := w.integrations.Calls(); len(calls) != 1 {
		t.Errorf("after the confirmation: %+v", calls)
	}
}
