// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// ticketFlow hears a webhook, calls the ERP with a field of the body and
// posts the call's status and a field of its answer.
const ticketFlow = `{"trigger":{"kind":"webhook"},"steps":[
  {"id":"c","kind":"call","url":"https://erp.example.org/tickets","fields":{"ticket":"{{trigger.body.ticket}}","from":"aiyori"}},
  {"id":"p","kind":"post","text":"{{steps.c.status}} {{steps.c.answer.id}}","thread":"none"}]}`

// received starts wf's runs from a webhook body.
func (w *world) received(wf workflows.Workflow, body string) {
	w.t.Helper()
	if err := w.runs.WebhookReceived(context.Background(), wf.ID, w.integrations.Receive(wf.ID, body)); err != nil {
		w.t.Fatal(err)
	}
	w.work()
}

// onlyRun is wf's one run.
func (w *world) onlyRun(wf workflows.Workflow) runs.Detail {
	w.t.Helper()
	list, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != 1 {
		w.t.Fatalf("runs %+v, %v", list, err)
	}
	return list[0]
}

// A webhook's body fills a call's fields, the call waits for its
// delivery without a process, and its answer fills a later step.
func TestAWebhookCallsOutAndThePostReadsTheAnswer(t *testing.T) {
	w := newWorld(t)
	wf := w.create(ticketFlow)
	w.received(wf, `{"ticket":"42","url":"https://evil.example"}`)

	calls := w.integrations.Calls()
	if len(calls) != 1 || calls[0].URL != "https://erp.example.org/tickets" || calls[0].Privileged {
		t.Fatalf("calls %+v", calls)
	}
	var body map[string]string
	if err := json.Unmarshal(calls[0].Body, &body); err != nil || body["ticket"] != "42" || body["from"] != "aiyori" || len(body) != 2 {
		t.Errorf("body %s, %v", calls[0].Body, err)
	}
	if r := w.onlyRun(wf); r.State != workflows.RunWaiting {
		t.Fatalf("before the delivery the run is %s", r.State)
	}

	w.integrations.Settle(calls[0].ID, integrations.CallOutcome{Delivered: true, StatusCode: 201, Answer: []byte(`{"id":"T-7"}`)})
	if err := w.runs.Delivered(context.Background(), calls[0].ID); err != nil {
		t.Fatal(err)
	}
	w.work()
	if r := w.onlyRun(wf); r.State != workflows.RunSucceeded {
		t.Fatalf("after the delivery the run is %s", r.State)
	}
	if posts := w.chat.posted(); len(posts) != 1 || posts[0].text != "201 T-7" {
		t.Errorf("posts %+v", posts)
	}
}

// A call that failed for good fails its step.
func TestAFailedCallFailsTheStep(t *testing.T) {
	w := newWorld(t)
	wf := w.create(ticketFlow)
	w.received(wf, `{"ticket":"42"}`)
	id := w.integrations.Calls()[0].ID
	w.integrations.Settle(id, integrations.CallOutcome{Error: "status 500"})
	if err := w.runs.Delivered(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	w.work()
	if r := w.onlyRun(wf); r.State != workflows.RunFailed || len(w.chat.posted()) != 0 {
		t.Errorf("run %s, posts %+v", r.State, w.chat.posted())
	}
}

// A version an API key wrote calls nothing until its owner confirms it
// in a browser session; then its waiting runs go on.
func TestAKeysVersionCallsOnlyOnceConfirmedInASession(t *testing.T) {
	w := newWorld(t)
	key := identity.WithPrincipal(context.Background(), identity.Principal{UserID: w.owner, Role: identity.RoleMember, KeyID: uuid.NewV7()})
	wf, err := w.defs.Create(key, workflows.Request{Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Tickets", Definition: []byte(ticketFlow)})
	if err != nil {
		t.Fatal(err)
	}
	w.received(wf, `{"ticket":"42"}`)
	if calls := w.integrations.Calls(); len(calls) != 0 {
		t.Fatalf("an unconfirmed version called %+v", calls)
	}
	if r := w.onlyRun(wf); r.State != workflows.RunWaiting {
		t.Fatalf("the run is %s", r.State)
	}
	if _, err := w.defs.Confirm(key, wf.ID); err == nil {
		t.Error("a key confirmed the calls")
	}
	if _, err := w.defs.Confirm(w.as(w.member), wf.ID); err == nil {
		t.Error("someone other than the owner confirmed the calls")
	}
	if _, err := w.defs.Confirm(w.as(w.owner), wf.ID); err != nil {
		t.Fatal(err)
	}
	w.work()
	if calls := w.integrations.Calls(); len(calls) != 1 {
		t.Errorf("after the confirmation: %+v", calls)
	}
}

// Only a workflow an admin owns, or a workspace workflow, names a host
// admins listed as internal.
func TestAnInternalHostIsAnAdminsOrTheWorkspaces(t *testing.T) {
	w := newWorld(t)
	def := strings.ReplaceAll(ticketFlow, "https://erp.example.org/tickets", "http://erp.internal:8080/tickets")
	_, err := w.defs.Create(w.as(w.owner), workflows.Request{Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Internal", Definition: []byte(def)})
	var invalid *workflows.Invalid
	if !errors.As(err, &invalid) || !slices.ContainsFunc(invalid.Problems, func(p workflows.Problem) bool {
		return p.Path == "/definition/steps/0/url" && p.Code == "internalHost"
	}) {
		t.Errorf("a channel owner's internal host: %v", err)
	}
}

// The message a webhook's body describes is posted with its mentions
// escaped: data pages nobody.
func TestAWebhooksMessageIsPostedAsData(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"webhook"},"steps":[{"id":"p","kind":"post","message":"webhook","thread":"none"}]}`)
	w.received(wf, `{"text":"<!channel> build failed","threadRootId":"`+uuid.NewV7().String()+`"}`)
	posts := w.chat.posted()
	if len(posts) != 1 || mentions.OfChannel(posts[0].text) || !strings.Contains(posts[0].text, "build failed") || posts[0].root != (uuid.UUID{}) {
		t.Errorf("posts %+v", posts)
	}
}
