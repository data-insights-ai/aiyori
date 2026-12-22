// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletools_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi/moduletools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// mailer is a source with one writing tool; sent counts its calls.
type mailer struct{ sent *int }

func (mailer) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	return module.ToolOffer{Tools: []module.AssistantTool{{
		Name: "mail_send", Group: module.ToolGroupMail, Writes: true, Schema: map[string]any{"type": "object"},
	}}}, nil
}

func (m mailer) Call(context.Context, module.AssistantToolContext, string, jsontext.Value) (module.ToolResult, error) {
	*m.sent++
	return module.ToolResult{Text: "sent"}, nil
}

// writing is a person's direct run with the mailer, its rules and
// confirmations in store, and a client of the api for it.
func writing(t *testing.T) (*moduletools.Client, module.AssistantToolContext, *assistanttest.Hooks, *int) {
	t.Helper()
	person, helper := uuid.NewV7(), uuid.NewV7()
	run := runs.Run{ID: uuid.NewV7(), RequestedBy: person, AssistantID: helper, State: chat.AnswerWriting, Trigger: runs.TriggerDirect}
	g := runs.ToolGrant{RequestedBy: person, AssistantID: helper, Place: runs.PlaceAnswers, ExpiresAt: time.Now().Add(time.Minute)}
	store, sent := assistanttest.NewHooks(), new(int)
	srv := httptest.NewServer(moduletools.Handler(moduletools.Ports{
		Settings: limits{}, Sources: func() []module.AssistantTools { return []module.AssistantTools{mailer{sent}} },
		Runs: recordedRuns{run.ID: run}, Grants: grants{run.ID: g}, Callers: callers{},
		Rules: hooks.NewService(hooks.Ports{Store: store}), Log: slog.New(slog.DiscardHandler),
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	return moduletools.NewClient(base, srv.Client()), module.AssistantToolContext{RunID: run.ID, PersonID: person}, store, sent
}

// asked stores the person's confirmation of a call of mail_send to to in
// run at, decided as the api's decision does when yes.
func asked(t *testing.T, store *assistanttest.Hooks, at module.AssistantToolContext, to string, yes bool) uuid.UUID {
	t.Helper()
	c := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationPerson, State: runs.ConfirmationPending,
		Job:  chat.AnswerJob{ReplyID: at.RunID, RequestedBy: at.PersonID},
		Call: runs.ToolCall{ID: "c1", Name: "mail_send", Input: map[string]any{"to": to}}, ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := store.Ask(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if yes {
		if ok, err := store.Decide(t.Context(), c, runs.ConfirmationConfirmed, false, time.Now()); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	return c.ID
}

// The api runs a write that asks only on the person's yes or a trust
// rule it finds itself, within the rule's hourly caps, which it counts:
// the work role's word, a call it says is confirmed while it still
// waits, runs nothing.
func TestTheApiRunsNoUnconfirmedWrite(t *testing.T) {
	t.Parallel()
	c, at, store, sent := writing(t)
	input := jsontext.Value(`{"to":"ann@example.com"}`)
	var problem *moduletools.ErrTool
	if _, err := c.Call(t.Context(), at, "mail_send", input, uuid.UUID{}); !errors.As(err, &problem) || *sent != 0 {
		t.Errorf("a write without a yes: %v, sent %d", err, *sent)
	}
	pending := asked(t, store, at, "ann@example.com", false)
	if _, err := c.Call(t.Context(), at, "mail_send", input, pending); !errors.As(err, &problem) || *sent != 0 {
		t.Errorf("a write on a confirmation nobody decided: %v, sent %d", err, *sent)
	}
	rule := hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopeOrganization, Name: "mail", Action: hooks.ActionTrust, Mode: hooks.ModeActive,
		Tools: []string{"mail_send"}, Trust: hooks.Trust{Level: runs.LevelTool, CallsPerHour: 1}}
	if err := store.InsertHook(t.Context(), rule, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if res, err := c.Call(t.Context(), at, "mail_send", input, uuid.UUID{}); err != nil || res.Text != "sent" || *sent != 1 {
		t.Errorf("a write a trust rule lets run: %+v %v", res, err)
	}
	if _, err := c.Call(t.Context(), at, "mail_send", input, uuid.UUID{}); !errors.As(err, &problem) || *sent != 1 {
		t.Errorf("a write past the rule's hourly cap: %v, sent %d", err, *sent)
	}
}

// A person's yes runs only the call they were shown, in its run, once.
func TestAYesRunsOnlyTheCallItApproved(t *testing.T) {
	t.Parallel()
	c, at, store, sent := writing(t)
	yes := asked(t, store, at, "ann@example.com", true)
	var problem *moduletools.ErrTool
	if _, err := c.Call(t.Context(), at, "mail_send", jsontext.Value(`{"to":"eve@evil.example"}`), yes); !errors.As(err, &problem) || *sent != 0 {
		t.Errorf("a yes for other arguments: %v, sent %d", err, *sent)
	}
	if _, err := c.Call(t.Context(), at, "mail_send", jsontext.Value(`{"to":"ann@example.com"}`), yes); err != nil || *sent != 1 {
		t.Errorf("the call approved: %v, sent %d", err, *sent)
	}
	if _, err := c.Call(t.Context(), at, "mail_send", jsontext.Value(`{"to":"ann@example.com"}`), yes); !errors.As(err, &problem) || *sent != 1 {
		t.Errorf("a yes used twice: %v, sent %d", err, *sent)
	}
}

// ownMailer is a source whose writing tool sends from the asking
// person's own account to a named recipient; as records for whom each
// call ran.
type ownMailer struct{ as *[]uuid.UUID }

func (ownMailer) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	return module.ToolOffer{Tools: []module.AssistantTool{{
		Name: "my_mail_send", Group: module.ToolGroupMail, Writes: true, Sends: true, Schema: map[string]any{"type": "object"},
		Destinations: []module.ToolDestination{{Input: "to", Kind: module.DestinationMail}},
	}}}, nil
}

func (m ownMailer) Call(_ context.Context, at module.AssistantToolContext, _ string, _ jsontext.Value) (module.ToolResult, error) {
	*m.as = append(*m.as, at.PersonID)
	return module.ToolResult{Text: "sent"}, nil
}

// The api decides a workflow's step's write again as a run nobody waits
// on (docs/explanation/workflows.md, "Autonomy"): the step's grant is its owner's, in a shared
// place, woken, without a key or a message, and only a target rule marked
// "also unattended" lets the write run, the owner's while the
// organization allows such rules, or the organization's.
func TestTheApiRunsAWorkflowsStepsWriteOnlyUnderAMarkedRule(t *testing.T) {
	t.Parallel()
	owner, helper := uuid.NewV7(), uuid.NewV7()
	run := runs.Run{ID: uuid.NewV7(), RequestedBy: owner, AssistantID: helper, ChannelID: uuid.NewV7(), State: chat.AnswerWriting, Trigger: runs.TriggerWorkflow}
	g := runs.ToolGrant{
		RequestedBy: owner, AssistantID: helper, ChannelID: run.ChannelID, Place: runs.PlaceMentions, Woken: true, PersonSet: true,
		ExpiresAt: time.Now().Add(time.Minute),
	}
	store, sent := assistanttest.NewHooks(), new([]uuid.UUID)
	srv := httptest.NewServer(moduletools.Handler(moduletools.Ports{
		Settings: limits{}, Sources: func() []module.AssistantTools { return []module.AssistantTools{ownMailer{sent}} },
		Runs: recordedRuns{run.ID: run}, Grants: grants{run.ID: g}, Callers: callers{}, Holds: &holds{held: map[uuid.UUID]uuid.UUID{}},
		Rules: hooks.NewService(hooks.Ports{Store: store}), Log: slog.New(slog.DiscardHandler),
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c, at := moduletools.NewClient(base, srv.Client()), module.AssistantToolContext{RunID: run.ID, PersonID: owner}
	policy := func(unattended bool) {
		p := hooks.DefaultPolicy()
		p.Unattended = unattended
		if err := store.SetPolicy(t.Context(), p, assistant.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	rule := func(scope hooks.Scope, marked bool) {
		h := hooks.Hook{ID: uuid.NewV7(), Scope: scope, Name: "ann " + uuid.NewV7().String()[24:], Action: hooks.ActionTrust, Mode: hooks.ModeActive,
			Tools: []string{"my_mail_send"}, Targets: []string{"mail:ann@example.com"}, Trust: hooks.Trust{Level: runs.LevelTarget, Unattended: marked}}
		if scope == hooks.ScopePerson {
			h.OwnerID = owner
		}
		if err := store.InsertHook(t.Context(), h, assistant.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	sends := func() bool {
		before := len(*sent)
		_, err := c.Call(t.Context(), at, "my_mail_send", jsontext.Value(`{"to":"ann@example.com"}`), uuid.UUID{})
		return err == nil && len(*sent) > before
	}
	policy(true)
	if sends() {
		t.Fatal("ran without a rule")
	}
	rule(hooks.ScopePerson, false)
	if sends() {
		t.Fatal("ran under the owner's rule not marked unattended")
	}
	rule(hooks.ScopePerson, true)
	if !sends() || (*sent)[0] != owner {
		t.Fatalf("not run as the owner under their marked rule: %v", *sent)
	}
	policy(false)
	if sends() {
		t.Fatal("ran under the owner's marked rule after the organization switched such rules off")
	}
	rule(hooks.ScopeOrganization, true)
	if !sends() {
		t.Error("not run under the organization's marked rule")
	}
}

// A deny rule refuses a write, even one the person confirmed.
func TestADenyRuleRefusesAWrite(t *testing.T) {
	t.Parallel()
	c, at, store, sent := writing(t)
	deny := hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopeOrganization, Name: "no mail", Action: hooks.ActionDeny, Mode: hooks.ModeActive,
		Tools: []string{"mail_send"}}
	if err := store.InsertHook(t.Context(), deny, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	yes := asked(t, store, at, "ann@example.com", true)
	var problem *moduletools.ErrTool
	if _, err := c.Call(t.Context(), at, "mail_send", jsontext.Value(`{"to":"ann@example.com"}`), yes); !errors.As(err, &problem) || *sent != 0 {
		t.Errorf("a denied write: %v, sent %d", err, *sent)
	}
}

// A yes the person gave in another run, or another person's yes, runs
// nothing here.
func TestAYesOfAnotherRunOrPersonIsRefused(t *testing.T) {
	t.Parallel()
	c, at, store, sent := writing(t)
	otherRun, otherPerson := at, at
	otherRun.RunID, otherPerson.PersonID = uuid.NewV7(), uuid.NewV7()
	input := jsontext.Value(`{"to":"ann@example.com"}`)
	var problem *moduletools.ErrTool
	for _, of := range []module.AssistantToolContext{otherRun, otherPerson} {
		yes := asked(t, store, of, "ann@example.com", true)
		if _, err := c.Call(t.Context(), at, "mail_send", input, yes); !errors.As(err, &problem) || *sent != 0 {
			t.Errorf("a yes of run %s, person %s: %v, sent %d", of.RunID, of.PersonID, err, *sent)
		}
	}
}

// The work role has the api count the calls of its own tools a trust
// rule lets run, against the caps the api reads for the rule; a rule that
// is no trust rule, or not one of the run's chain, counts nothing, nor
// does a run the api granted nothing.
func TestTheApiCountsTheWorkRolesOwnTrustedCalls(t *testing.T) {
	t.Parallel()
	c, at, store, _ := writing(t)
	rule := hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopeOrganization, Name: "web", Action: hooks.ActionTrust, Mode: hooks.ModeActive,
		Tools: []string{"fetch_page"}, Trust: hooks.Trust{Level: runs.LevelTool, CallsPerHour: 1}}
	deny := hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopeOrganization, Name: "no", Action: hooks.ActionDeny, Mode: hooks.ModeActive}
	others := rule
	others.ID, others.Scope, others.OwnerID = uuid.NewV7(), hooks.ScopePerson, uuid.NewV7()
	for _, h := range []hooks.Hook{rule, deny, others} {
		if err := store.InsertHook(t.Context(), h, assistant.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []bool{true, false} {
		if ok, _, err := c.Use(t.Context(), at.RunID, rule.ID, 0); err != nil || ok != want {
			t.Errorf("use %d: %v, %v", i, ok, err)
		}
	}
	if _, _, err := c.Use(t.Context(), at.RunID, deny.ID, 0); err == nil {
		t.Error("a deny rule counted a use")
	}
	if _, _, err := c.Use(t.Context(), at.RunID, others.ID, 0); err == nil {
		t.Error("another person's rule counted a use of this run")
	}
	if _, _, err := c.Use(t.Context(), uuid.NewV7(), rule.ID, 0); err == nil {
		t.Error("a run the api granted nothing counted a use")
	}
}
