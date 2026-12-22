// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// derived describes the accounts in it as the invocations module would:
// an askable external agent, a workflow's account.
type derived map[uuid.UUID]identity.Described

func (d derived) DescribeServices(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Described, error) {
	out := map[uuid.UUID]identity.Described{}
	for _, id := range ids {
		if r, ok := d[id]; ok {
			out[id] = r
		}
	}
	return out, nil
}

// A user shows what it is (ADR 0040): a person no runtime, an assistant
// a hosted agent, a service account an external agent with whether it
// is askable and its host, or a workflow's account, which is no agent;
// the kind filter of the admins' list follows what it shows.
func TestAUserShowsWhatItIs(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	me := decode[api.User](t, c.do(http.MethodGet, "/me", nil))
	if me.Kind != api.KindPerson || me.Runtime != nil {
		t.Errorf("a person shows %s with the runtime %v", me.Kind, me.Runtime)
	}
	owner := uuid.UUID(me.Id)
	hosted, external, flow := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, u := range []identity.User{
		{ID: hosted, Kind: identity.KindAssistant, DisplayName: "Helper", OwnerID: &owner},
		{ID: external, Kind: identity.KindService, DisplayName: "Outside", OwnerID: &owner},
		{ID: flow, Kind: identity.KindService, DisplayName: "Nightly"},
	} {
		u.Role, u.CreatedAt = identity.RoleMember, time.Now()
		if err := c.store.InsertUser(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	service.SetRuntimes(derived{
		external: {Party: identity.PartyAgent, Runtime: identity.RuntimeExternal, Askable: true, Askers: "owner", Host: "agent.example"},
		flow:     {Party: identity.PartyWorkflow},
	})
	agents := decode[api.UserList](t, c.do(http.MethodGet, "/users?kind=agent", nil))
	if len(agents.Items) != 2 {
		t.Fatalf("the agents %+v, want the hosted and the external one", agents.Items)
	}
	for _, a := range agents.Items {
		showsAgent(t, a, external)
	}
	flows := decode[api.UserList](t, c.do(http.MethodGet, "/users?kind=workflow", nil))
	if len(flows.Items) != 1 || flows.Items[0].Kind != api.KindWorkflow || flows.Items[0].Runtime != nil {
		t.Errorf("the workflows' accounts %+v, want Nightly without a runtime", flows.Items)
	}
	entries := decode[api.DirectoryEntryList](t, c.do(http.MethodGet, "/directory/entries?id="+flow.String()+"&id="+external.String(), nil))
	for _, e := range entries.Items {
		is := uuid.UUID(e.Id) == external
		if (uuid.UUID(e.Id) == flow) != (e.Kind == api.KindWorkflow) || (e.Runtime != nil) != is || (e.Askers != nil && *e.Askers == api.AgentAskersOwner) != is {
			t.Errorf("the directory shows %s as %s with %v", e.DisplayName, e.Kind, e.Runtime)
		}
	}
}

// A hosted agent's keys are the other runtime's: its owner hears so
// (wrongRuntime), as the external agent's keys answer as before.
func TestAHostedAgentHasNoKeys(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	me := decode[api.User](t, c.do(http.MethodGet, "/me", nil))
	owner := uuid.UUID(me.Id)
	hosted := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindAssistant, DisplayName: "Helper", OwnerID: &owner, Role: identity.RoleMember, CreatedAt: time.Now(),
	}
	if err := c.store.InsertUser(t.Context(), hosted); err != nil {
		t.Fatal(err)
	}
	rec := c.do(http.MethodGet, "/agents/"+hosted.ID.String()+"/api-keys", nil)
	if rec.Code != http.StatusConflict {
		t.Errorf("a hosted agent's keys: %d %s, want 409", rec.Code, rec.Body)
	}
	rec = c.do(http.MethodGet, "/agents/"+uuid.NewV7().String()+"/api-keys", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("nobody's keys: %d, want 404", rec.Code)
	}
}

// showsAgent checks that a shows itself an agent: the external one
// external, askable by its owner and with its host, any other hosted.
func showsAgent(t *testing.T, a api.User, external uuid.UUID) {
	t.Helper()
	want := api.AgentRuntimeHosted
	if uuid.UUID(a.Id) == external {
		want = api.AgentRuntimeExternal
		if a.Askable == nil || !*a.Askable || a.Askers == nil || *a.Askers != api.AgentAskersOwner || a.Host == nil || *a.Host != "agent.example" {
			t.Errorf("the external agent shows askable %v, askers %v, host %v", a.Askable, a.Askers, a.Host)
		}
	}
	if a.Kind != api.KindAgent || a.Runtime == nil || *a.Runtime != want {
		t.Errorf("%s shows %s, %v, want an agent %s", a.DisplayName, a.Kind, a.Runtime, want)
	}
}
