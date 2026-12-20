// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// call queues a call of the workflow to url with body.
func call(h *integrationstest.Harness, workflowID uuid.UUID, url string, privileged bool, body string) (uuid.UUID, error) {
	id := uuid.NewV7()
	return id, h.Service.Call(h.T.Context(), integrations.Call{
		ID: id, WorkflowID: workflowID, URL: url, Privileged: privileged,
		Body: func(uuid.UUID) ([]byte, error) { return []byte(body), nil },
	})
}

// A workflow's webhook takes a body only with its latest token, keeps it
// for the workflows module and tells it so, with ids alone.
func TestAWorkflowsWebhookTakesItsLatestTokenAndKeepsTheBody(t *testing.T) {
	h := integrationstest.NewHarness(t)
	workflow := uuid.NewV7()
	if err := h.Service.VerifyWorkflowToken(t.Context(), workflow, "any"); !errors.Is(err, integrations.ErrBadToken) {
		t.Fatalf("a workflow without a token: %v", err)
	}
	first, err := h.Service.IssueWorkflowToken(t.Context(), workflow)
	if err != nil || !strings.Contains(first.URL, "/api/v1/hooks/workflows/"+workflow.String()+"?token=") {
		t.Fatalf("issued %+v, %v", first, err)
	}
	second, err := h.Service.IssueWorkflowToken(t.Context(), workflow)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Service.VerifyWorkflowToken(t.Context(), workflow, first.Token); !errors.Is(err, integrations.ErrBadToken) {
		t.Errorf("the rotated token still verifies: %v", err)
	}
	if err := h.Service.VerifyWorkflowToken(t.Context(), workflow, second.Token); err != nil {
		t.Fatalf("the new token: %v", err)
	}
	id, err := h.Service.ReceiveWorkflow(t.Context(), workflow, []byte(`{"ticket":"42"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.Service.ReceivedBody(t.Context(), id)
	if err != nil || string(got.Body) != `{"ticket":"42"}` || got.WorkflowID != workflow {
		t.Errorf("received %+v, %v", got, err)
	}
	events := h.Store.Events()
	if len(events) != 1 || events[0].Type != integrations.WebhookReceived || events[0].ReceivedID != id || events[0].WorkflowID != workflow {
		t.Errorf("events %+v", events)
	}
	if err := h.Service.ForgetReceived(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Service.ReceivedBody(t.Context(), id); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("a forgotten body: %v", err)
	}
	ends, err := h.Service.WorkflowEndpointsOf(t.Context(), workflow)
	if err != nil || ends.HookURL == "" || strings.Contains(ends.HookURL, "token") {
		t.Errorf("endpoints %+v, %v", ends, err)
	}
}

// A call is signed with the workflow's secret of the latest generation
// and its URL's bearer token, sent once per id, and its answer kept for
// the step, which call.settled wakes.
func TestAWorkflowsCallIsSignedSentOnceAndSettles(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) {
		return egress.Response{Status: 200, Body: []byte(`{"ok":true}`)}, nil
	}
	workflow := uuid.NewV7()
	secret, err := h.Service.RotateWorkflowSecret(t.Context(), workflow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Service.SetWorkflowBearer(t.Context(), workflow, toolURL, "Bearer "+grokKey); err != nil {
		t.Fatal(err)
	}
	id, err := call(h, workflow, toolURL, false, `{"a":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := h.Service.CallOutcomeOf(t.Context(), id); err != nil || out.Settled {
		t.Fatalf("before the worker: %+v, %v", out, err)
	}
	h.DeliverDue()
	h.DeliverDue()
	reqs := h.Sender.Requests()
	if len(reqs) != 1 {
		t.Fatalf("requests %+v", reqs)
	}
	r := reqs[0]
	if r.Headers["Authorization"] != "Bearer "+grokKey || string(r.Body) != `{"a":1}` || r.Headers[egress.HeaderDelivery] != id.String() {
		t.Errorf("request %+v", r)
	}
	if err := egress.Verify(secret, r.Body, r.Headers[egress.HeaderTimestamp], r.Headers[egress.HeaderSignature], h.Now); err != nil {
		t.Errorf("the signature does not verify with the shown secret: %v", err)
	}
	out, err := h.Service.CallOutcomeOf(t.Context(), id)
	if err != nil || !out.Settled || !out.Delivered || out.StatusCode != 200 || string(out.Answer) != `{"ok":true}` {
		t.Errorf("outcome %+v, %v", out, err)
	}
	if !slices.ContainsFunc(h.Store.Events(), func(e integrations.Event) bool {
		return e.Type == integrations.CallSettled && e.DeliveryID == id && e.WorkflowID == workflow
	}) {
		t.Errorf("no call.settled in %+v", h.Store.Events())
	}
	if _, err := call(h, workflow, toolURL, false, `{"a":1}`); err != nil {
		t.Fatal(err)
	}
	ends, err := h.Service.WorkflowEndpointsOf(t.Context(), workflow)
	if err != nil || !ends.BearerSet[toolURL] || len(ends.BearerSet) != 1 {
		t.Errorf("endpoints %+v, %v", ends, err)
	}
}

// Only a privileged call reaches a host admins listed as internal; data
// never chooses a URL, and a removed workflow's token takes nothing.
func TestAWorkflowReachesAnInternalHostOnlyPrivileged(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Hosts["erp.internal:8080"] = true
	workflow := uuid.NewV7()
	admins := privileges{workflow: true}
	h.Service.UseWorkflowPrivileges(admins)
	if _, err := call(h, workflow, "http://erp.internal:8080/hook", false, `{}`); !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("a channel owner's call to an internal host: %v", err)
	}
	if _, err := call(h, workflow, "http://erp.internal:8080/hook", true, `{}`); err != nil {
		t.Errorf("an admin's call: %v", err)
	}
	h.DeliverDue()
	if reqs := h.Sender.Requests(); len(reqs) != 1 || !reqs[0].Internal {
		t.Errorf("requests %+v", reqs)
	}
	hook, err := h.Service.IssueWorkflowToken(t.Context(), workflow)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Service.RemoveWorkflow(t.Context(), workflow); err != nil {
		t.Fatal(err)
	}
	if err := h.Service.VerifyWorkflowToken(t.Context(), workflow, hook.Token); !errors.Is(err, integrations.ErrBadToken) {
		t.Errorf("a removed workflow's token: %v", err)
	}
}

// privileges answers integrations.WorkflowPrivileges from a table: the
// workflows whose owner is an admin, or that are the workspace's.
type privileges map[uuid.UUID]bool

func (p privileges) PrivilegedNow(_ context.Context, id uuid.UUID) (bool, error) { return p[id], nil }

// A retry checks the internal host again: once the workflow's owner is
// no longer an admin, the call fails for good instead of reaching it.
func TestARetryReachesAnInternalHostOnlyWhileStillPrivileged(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Hosts["erp.internal:8080"] = true
	workflow := uuid.NewV7()
	admins := privileges{workflow: true}
	h.Service.UseWorkflowPrivileges(admins)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) { return egress.Response{Status: 503}, egress.ErrStatus }
	id, err := call(h, workflow, "http://erp.internal:8080/hook", true, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	h.DeliverDue()
	if reqs := h.Sender.Requests(); len(reqs) != 1 || !reqs[0].Internal {
		t.Fatalf("first attempt %+v", reqs)
	}

	admins[workflow] = false
	h.Now = h.Now.Add(24 * time.Hour)
	h.DeliverDue()
	if reqs := h.Sender.Requests(); len(reqs) != 1 {
		t.Errorf("a retry reached the internal host: %+v", reqs)
	}
	out, err := h.Service.CallOutcomeOf(t.Context(), id)
	if err != nil || !out.Settled || out.Delivered {
		t.Errorf("outcome %+v, %v", out, err)
	}
}
