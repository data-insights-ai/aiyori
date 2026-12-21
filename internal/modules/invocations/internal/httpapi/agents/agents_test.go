// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package agents_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/httpapi/agents"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/roster"
)

var (
	ada, admin       = uuid.NewV7(), uuid.NewV7()
	helper, adasTool = uuid.NewV7(), uuid.NewV7()
)

// world records which operation each step called.
type world struct {
	module.Agents
	called []string
	keys   []identity.APIKey
}

func (w *world) record(_ context.Context, op string) {
	w.called = append(w.called, op)
}

// Get finds Ada's hosted helper and her service account.
func (w *world) Get(_ context.Context, id uuid.UUID) (roster.Agent, error) {
	switch id {
	case helper:
		return roster.Agent{ID: id, Runtime: identity.RuntimeHosted, Owner: ada}, nil
	case adasTool:
		return roster.Agent{
			ID: id, Runtime: identity.RuntimeExternal, Owner: ada, Askable: true, Host: "agent.example", Grant: &grants.Grant{Reach: grants.Message},
		}, nil
	}
	return roster.Agent{}, invocations.ErrNotFound
}

func (w *world) External(_ context.Context, u identity.User) (roster.Agent, error) {
	return roster.Agent{ID: u.ID, DisplayName: u.DisplayName, Runtime: identity.RuntimeExternal, Disabled: u.Disabled}, nil
}

func (w *world) CreateHosted(ctx context.Context, name string, _ api.AgentOwner, _ api.HostedAgentSettings) (api.HostedAgent, error) {
	w.record(ctx, "createAssistant")
	return api.HostedAgent{DisplayName: name}, nil
}

func (w *world) ChangeHosted(ctx context.Context, _ uuid.UUID, c api.HostedAgentChange) (api.HostedAgent, error) {
	w.record(ctx, "updateAssistant")
	return api.HostedAgent{DisplayName: *c.DisplayName}, nil
}

func (w *world) CreateServiceAccount(ctx context.Context, req externalagents.NewServiceAccount) (identity.User, error) {
	w.record(ctx, "createServiceAccount")
	if req.Personal == nil || !*req.Personal {
		return identity.User{}, errors.New("not the owner's")
	}
	return identity.User{ID: uuid.NewV7(), DisplayName: req.DisplayName}, nil
}

func (w *world) RenameServiceAccount(ctx context.Context, id uuid.UUID, name string) (identity.User, error) {
	w.record(ctx, "rename")
	return identity.User{ID: id, DisplayName: name}, nil
}

func (w *world) DisableMyServiceAccount(ctx context.Context, id uuid.UUID) (identity.User, error) {
	w.record(ctx, "disableMyServiceAccount")
	return identity.User{ID: id, Disabled: true}, nil
}

func (w *world) ServiceAccountKeys(ctx context.Context, _ uuid.UUID) ([]identity.APIKey, error) {
	if p, _ := identity.PrincipalFrom(ctx); p.UserID != ada {
		return nil, identity.ErrForbidden
	}
	return w.keys, nil
}

func (w *world) DisableUser(ctx context.Context, id uuid.UUID) (identity.User, error) {
	w.record(ctx, "disableUser")
	return identity.User{ID: id, Disabled: true}, nil
}

func (w *world) EnableUser(ctx context.Context, id uuid.UUID) (identity.User, error) {
	w.record(ctx, "enableUser")
	return identity.User{ID: id}, nil
}

func (w *world) ChannelGrant(ctx context.Context, _, _ uuid.UUID) (string, bool, bool, error) {
	w.record(ctx, "channelGrant")
	return string(api.InvocationGrantThread), true, true, nil
}

func newService(w *world) *agents.Service {
	return agents.New(agents.Ports{Roster: w, Hosted: w, Accounts: w, Users: w, Grants: w})
}

func as(t *testing.T, id uuid.UUID, role identity.Role, scopes ...string) context.Context {
	p := identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()}
	if scopes != nil {
		p = identity.Principal{UserID: id, Role: role, KeyID: uuid.NewV7(), Scopes: scopes}
	}
	return identity.WithPrincipal(t.Context(), p)
}

// Each runtime is made by the operation it replaced, with that
// operation's scope: a key without it is refused, whatever agent scope
// it holds.
func TestAnAgentIsCreatedByItsRuntimesOperation(t *testing.T) {
	w := &world{}
	s := newService(w)
	settings := &api.HostedAgentSettings{Provider: "anthropic", Model: "m"}
	got, err := s.Create(as(t, ada, identity.RoleMember), api.AgentRequest{Runtime: api.AgentRuntimeHosted, DisplayName: "Helper", Hosted: settings})
	if err != nil || got.Runtime != identity.RuntimeHosted || got.Hosted == nil || got.Hosted.Settings.DisplayName != "Helper" {
		t.Errorf("hosted: %+v, %v", got, err)
	}
	got, err = s.Create(as(t, ada, identity.RoleMember), api.AgentRequest{Runtime: api.AgentRuntimeExternal, DisplayName: "Tool", Owner: api.AgentOwnerMe})
	if err != nil || got.Runtime != identity.RuntimeExternal || got.DisplayName != "Tool" {
		t.Errorf("external: %+v, %v", got, err)
	}
	if !slices.Equal(w.called, []string{"createAssistant", "createServiceAccount"}) {
		t.Errorf("called %v", w.called)
	}
	key := as(t, ada, identity.RoleMember, identity.ScopeAgentWrite)
	_, err = s.Create(key, api.AgentRequest{Runtime: api.AgentRuntimeHosted, DisplayName: "Helper", Hosted: settings})
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a key without assistant:write: %v", err)
	}
	key = as(t, ada, identity.RoleMember, identity.ScopeAgentWrite, identity.ScopeAssistantWrite)
	_, err = s.Create(key, api.AgentRequest{Runtime: api.AgentRuntimeExternal, DisplayName: "Tool", Owner: api.AgentOwnerMe})
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a key without identity:write: %v", err)
	}
	for name, req := range map[string]api.AgentRequest{
		"hosted without settings": {Runtime: api.AgentRuntimeHosted, DisplayName: "x"},
		"external with settings":  {Runtime: api.AgentRuntimeExternal, DisplayName: "x", Hosted: settings},
		"hosted with a role":      {Runtime: api.AgentRuntimeHosted, DisplayName: "x", Hosted: settings, Role: new(api.Role("admin"))},
		"a runtime there is not":  {Runtime: "none", DisplayName: "x"},
	} {
		_, err := s.Create(as(t, ada, identity.RoleMember), req)
		if !errors.Is(err, invocations.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An external agent's hosted settings are the other runtime's; its name
// changes through identity.
func TestAnExternalAgentHasNoHostedSettings(t *testing.T) {
	w := &world{}
	s := newService(w)
	_, err := s.Change(as(t, ada, identity.RoleMember), adasTool, api.AgentChange{Hosted: &api.HostedAgentChange{Model: new("m")}})
	if !errors.Is(err, identity.ErrWrongRuntime) {
		t.Errorf("hosted settings: %v", err)
	}
	got, err := s.Change(as(t, ada, identity.RoleMember), adasTool, api.AgentChange{DisplayName: new("Notes")})
	if err != nil || got.DisplayName != "Notes" {
		t.Errorf("renamed: %+v, %v", got, err)
	}
	got, err = s.Change(as(t, ada, identity.RoleMember), helper, api.AgentChange{DisplayName: new("Desk")})
	if err != nil || got.Hosted == nil || got.Hosted.Settings.DisplayName != "Desk" {
		t.Errorf("a hosted one renamed: %+v, %v", got, err)
	}
	other := api.AgentChange{DisplayName: new("Desk"), Hosted: &api.HostedAgentChange{DisplayName: new("Other")}}
	_, err = s.Change(as(t, ada, identity.RoleMember), helper, other)
	if !errors.Is(err, invocations.ErrInvalidInput) {
		t.Errorf("two names: %v", err)
	}
	if _, err := s.Change(as(t, ada, identity.RoleMember), uuid.NewV7(), api.AgentChange{DisplayName: new("x")}); !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("an agent nobody sees: %v", err)
	}
}

// Its owner disables an external agent as their own, an admin as any
// account; only an admin enables one again.
func TestAnExternalAgentIsDisabledAsBefore(t *testing.T) {
	w := &world{}
	s := newService(w)
	for _, c := range []struct {
		ctx      context.Context
		disabled bool
	}{
		{as(t, ada, identity.RoleMember), true},
		{as(t, admin, identity.RoleAdmin), true},
		{as(t, admin, identity.RoleAdmin), false},
	} {
		got, err := s.SetDisabled(c.ctx, adasTool, c.disabled)
		if err != nil || got.Disabled != c.disabled {
			t.Errorf("%+v, %v", got, err)
		}
	}
	// Each change looks the agent up as one the caller manages, by the write scope.
	want := []string{"managed", "disableMyServiceAccount", "managed", "disableUser", "managed", "enableUser"}
	if !slices.Equal(w.called, want) {
		t.Errorf("called %v, want %v", w.called, want)
	}
}

// What an external agent may post is told only whoever manages its keys;
// its grant is the channel's where one is set.
func TestAnExternalAgentsCapabilities(t *testing.T) {
	w := &world{keys: []identity.APIKey{{Scopes: []string{identity.ScopeChatWrite}}, {Scopes: []string{identity.ScopeScheduleWrite}}}}
	s := newService(w)
	got, err := s.Capabilities(as(t, ada, identity.RoleMember), adasTool, uuid.NewV7())
	if err != nil || got.Runtime != api.AgentRuntimeExternal || got.External == nil {
		t.Fatalf("%+v, %v", got, err)
	}
	e := got.External
	if !e.Askable || e.Host == nil || *e.Host != "agent.example" ||
		e.Grant == nil || *e.Grant != api.InvocationGrantThread || e.Documents == nil || !*e.Documents {
		t.Errorf("its facts %+v", e)
	}
	want := []api.ExternalAgentCapabilitiesPosts{
		api.ExternalAgentCapabilitiesPostsMessage, api.ExternalAgentCapabilitiesPostsReaction, api.ExternalAgentCapabilitiesPostsProposal,
	}
	if e.Posts == nil || !slices.Equal(*e.Posts, want) {
		t.Errorf("its owner reads posts %v", e.Posts)
	}
	got, err = s.Capabilities(as(t, uuid.NewV7(), identity.RoleMember), adasTool, uuid.UUID{})
	if err != nil || got.External == nil || got.External.Posts != nil {
		t.Errorf("anyone else: %+v, %v", got, err)
	}
}

// Managed implements agents.Roster: as Get, for a change.
func (w *world) Managed(ctx context.Context, id uuid.UUID) (roster.Agent, error) {
	w.called = append(w.called, "managed")
	return w.Get(ctx, id)
}

// A channel's grant is its agent policy: a key without agent:read, such
// as one with only identity:read, is told no grant for the channel.
func TestAKeyWithoutAgentReadGetsNoChannelGrant(t *testing.T) {
	w := &world{}
	got, err := newService(w).Capabilities(as(t, ada, identity.RoleMember, identity.ScopeIdentityRead), adasTool, uuid.NewV7())
	if err != nil || got.External == nil || got.External.Grant != nil || got.External.Documents != nil || slices.Contains(w.called, "channelGrant") {
		t.Errorf("%+v, %v, called %v", got.External, err, w.called)
	}
	got, err = newService(w).Capabilities(as(t, ada, identity.RoleMember, identity.ScopeIdentityRead, identity.ScopeAgentRead), adasTool, uuid.NewV7())
	if err != nil || got.External == nil || got.External.Grant == nil || *got.External.Grant != api.InvocationGrantThread {
		t.Errorf("with agent:read: %+v, %v", got.External, err)
	}
}
