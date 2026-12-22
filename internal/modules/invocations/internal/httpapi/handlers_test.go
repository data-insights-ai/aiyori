// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/httpapi/agents"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/roster"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// research is the assistant module's list: the organization's Research.
type research struct{}

func (research) Visible(context.Context) ([]module.HostedAgent, error) {
	return []module.HostedAgent{{ID: uuid.NewV7(), DisplayName: "Research", Initials: "RE", Owner: invocations.Nobody}}, nil
}

func (research) VisibleOne(context.Context, uuid.UUID) (module.HostedAgent, bool, error) {
	return module.HostedAgent{}, false, nil
}

// world is a public channel its owner owns, a direct conversation of ada
// and bob, and the owner's outside agent with one logged call.
type world struct {
	h                       *httpapi.Handlers
	byAdmin, byOwner, byAda context.Context
	channel, direct, agent  types.UUID
}

func newWorld(t *testing.T, runtimes ...identity.RuntimeTeller) world {
	var teller identity.RuntimeTeller
	if len(runtimes) > 0 {
		teller = runtimes[0]
	}
	t.Helper()
	owner, admin, ada, bob, agent := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	channel, direct := uuid.NewV7(), uuid.NewV7()
	channels := invocationstest.NewChannels()
	channels.Add(chat.Channel{ID: channel, Kind: chat.KindPublic}, map[uuid.UUID]chat.Role{owner: chat.RoleOwner})
	_, key := chat.DirectKey([]uuid.UUID{ada, bob})
	channels.Add(chat.Channel{ID: direct, Kind: chat.KindDirect, DirectKey: key}, map[uuid.UUID]chat.Role{ada: chat.RoleMember, bob: chat.RoleMember})
	store := invocationstest.NewStore()
	s := invocations.NewService(invocations.Ports{
		Store: store, Channels: channels, People: invocationstest.People{}, Members: invocationstest.Members{channel: {owner}},
		Owners:   invocationstest.Owners{owner: {agent}},
		Accounts: invocationstest.Accounts{Of: map[uuid.UUID]identity.Kind{agent: identity.KindService}},
		Agents:   invocationstest.Agents{agent: {Account: invocations.Account{Kind: identity.KindService}, Owner: owner}},
		Webhooks: invocationstest.Webhooks{Hosts: map[uuid.UUID]string{agent: "agent.example"}},
		CapSizes: invocations.CapSizes{PerAsker: 30, PerChannel: 60},
	})
	err := store.OpenInvocation(t.Context(), invocations.Invocation{
		ID: uuid.NewV7(), AgentID: agent, AskerID: ada, ChannelID: channel, MessageID: uuid.NewV7(), Trigger: invocations.TriggerMention,
		Hops: 1, Grant: invocations.Grant{Reach: invocations.ReachMessage}, Runtime: invocations.RuntimeExternal, Host: "agent.example",
		CreatedAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	as := func(id uuid.UUID, role identity.Role) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()})
	}
	list := roster.New(roster.Sources{
		Assistants: research{},
		Own: func(context.Context) ([]identity.User, error) {
			return []identity.User{{ID: agent, Kind: identity.KindService, DisplayName: "Tool", OwnerID: &owner}}, nil
		},
		Every: func(context.Context, string, int) ([]identity.User, string, error) {
			return nil, "", identity.ErrForbidden
		},
		Account:  func(context.Context, uuid.UUID) (identity.User, error) { return identity.User{}, identity.ErrForbidden },
		Describe: s.DescribeServices,
	}, plainSealer{})
	return world{
		h:       httpapi.NewHandlers(s, list, agents.New(agents.Ports{Roster: list, Grants: s}), teller),
		byAdmin: as(admin, identity.RoleAdmin), byOwner: as(owner, identity.RoleMember), byAda: as(ada, identity.RoleMember),
		channel: types.UUID(channel), direct: types.UUID(direct), agent: types.UUID(agent),
	}
}

// plainSealer seals nothing: the roster's own tests check the binding.
type plainSealer struct{}

func (plainSealer) Seal(_ context.Context, plain []byte, _ ...string) ([]byte, error) {
	return plain, nil
}

func (plainSealer) Open(_ context.Context, sealed []byte, _ ...string) ([]byte, error) {
	return sealed, nil
}

// must fails t on err; the answer was checked where it was received.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The workspace's settings name the caps the operator set, read and
// changed alike, so the admins see them beside the switch.
func TestTheAgentSettingsNameTheCaps(t *testing.T) {
	w := newWorld(t)
	want := func(s api.AgentWorkspaceSettings) bool {
		return s.InvocationsPerAskerPerHour == 30 && s.InvocationsPerChannelPerHour == 60
	}
	read, err := w.h.GetAgentSettings(w.byAda, api.GetAgentSettingsRequestObject{})
	must(t, err)
	apitest.Answer(t, read)
	if !want(api.AgentWorkspaceSettings(read.(api.GetAgentSettings200JSONResponse))) {
		t.Fatalf("read %+v", read)
	}
	set, err := w.h.UpdateAgentSettings(w.byAdmin, api.UpdateAgentSettingsRequestObject{Body: &api.AgentSettings{MentionWithoutMembership: true}})
	must(t, err)
	apitest.Answer(t, set)
	if !want(api.AgentWorkspaceSettings(set.(api.UpdateAgentSettings200JSONResponse))) {
		t.Fatalf("set %+v", set)
	}
}

// A conversation's operations answer as the contract says: the
// workspace's switch, a channel's switch and grant, a person's yes.
func TestTheConversationsOperationsAnswerAsTheContractSays(t *testing.T) {
	w := newWorld(t)
	h, ch, ag := w.h, w.channel, w.agent
	settings, err := h.UpdateAgentSettings(w.byAdmin, api.UpdateAgentSettingsRequestObject{Body: &api.AgentSettings{MentionWithoutMembership: true}})
	must(t, err)
	apitest.Answer(t, settings)
	read, err := h.GetAgentSettings(w.byAda, api.GetAgentSettingsRequestObject{})
	must(t, err)
	apitest.Answer(t, read)
	switched, err := h.UpdateChannelAgentSwitch(w.byOwner, api.UpdateChannelAgentSwitchRequestObject{ChannelId: ch, Body: &api.ChannelAgentSwitch{Off: true}})
	must(t, err)
	apitest.Answer(t, switched)
	set, err := h.SetChannelAgentPolicy(w.byOwner, api.SetChannelAgentPolicyRequestObject{
		ChannelId: ch, AgentId: ag, Body: &api.AgentPolicyInput{Grant: api.InvocationGrantThread},
	})
	must(t, err)
	apitest.Answer(t, set)
	access, err := h.GetChannelAgentAccess(w.byOwner, api.GetChannelAgentAccessRequestObject{ChannelId: ch})
	must(t, err)
	apitest.Answer(t, access)
	removed, err := h.DeleteChannelAgentPolicy(w.byOwner, api.DeleteChannelAgentPolicyRequestObject{ChannelId: ch, AgentId: ag})
	must(t, err)
	apitest.Answer(t, removed)
	yes, err := h.GiveAgentConsent(w.byAda, api.GiveAgentConsentRequestObject{ChannelId: w.direct, AgentId: ag})
	must(t, err)
	apitest.Answer(t, yes)
	withdrawn, err := h.WithdrawAgentConsent(w.byAda, api.WithdrawAgentConsentRequestObject{ChannelId: w.direct, AgentId: ag})
	must(t, err)
	apitest.Answer(t, withdrawn)
}

// An agent's operations answer as the contract says: the owner's opt-in
// and opt-out, the notice and both logs.
func TestTheAgentsOperationsAnswerAsTheContractSays(t *testing.T) {
	w := newWorld(t)
	h, ag := w.h, w.agent
	in, err := h.OptInToAgentEnvelope(w.byOwner, api.OptInToAgentEnvelopeRequestObject{
		AgentId: ag, Body: &api.AgentEnvelopeInput{Version: invocations.EnvelopeVersion},
	})
	must(t, err)
	apitest.Answer(t, in)
	envelope, err := h.GetAgentEnvelope(w.byOwner, api.GetAgentEnvelopeRequestObject{AgentId: ag})
	must(t, err)
	apitest.Answer(t, envelope)
	if got, ok := envelope.(api.GetAgentEnvelope200JSONResponse); !ok || got.Askers != api.AgentAskersOwner {
		t.Errorf("without a choice: %+v", envelope)
	}
	wider, err := h.OptInToAgentEnvelope(w.byOwner, api.OptInToAgentEnvelopeRequestObject{
		AgentId: ag, Body: &api.AgentEnvelopeInput{Version: invocations.EnvelopeVersion, Askers: new(api.AgentAskersMembers)},
	})
	must(t, err)
	apitest.Answer(t, wider)
	if got, ok := wider.(api.OptInToAgentEnvelope200JSONResponse); !ok || got.Askers != api.AgentAskersMembers {
		t.Errorf("members: %+v", wider)
	}
	notice, err := h.GetAgentNotice(w.byAda, api.GetAgentNoticeRequestObject{AgentId: ag})
	must(t, err)
	apitest.Answer(t, notice)
	shown, err := h.AcknowledgeAgentNotice(w.byAda, api.AcknowledgeAgentNoticeRequestObject{
		AgentId: ag, Body: &api.AgentNoticeAcknowledgement{Host: "agent.example"},
	})
	must(t, err)
	apitest.Answer(t, shown)
	all, err := h.ListAgentInvocations(w.byAdmin, api.ListAgentInvocationsRequestObject{})
	must(t, err)
	apitest.Answer(t, all)
	mine, err := h.ListMyAgentInvocations(w.byOwner, api.ListMyAgentInvocationsRequestObject{AgentId: ag})
	must(t, err)
	apitest.Answer(t, mine)
	out, err := h.OptOutOfAgentEnvelope(w.byOwner, api.OptOutOfAgentEnvelopeRequestObject{AgentId: ag})
	must(t, err)
	apitest.Answer(t, out)
}

// The list of every agent and one agent answer as the contract says, the
// assistant with its default grant, the service account without one
// while it is no outside agent.
func TestTheAgentListAnswersAsTheContractSays(t *testing.T) {
	w := newWorld(t)
	list, err := w.h.ListAgents(w.byOwner, api.ListAgentsRequestObject{})
	must(t, err)
	apitest.Answer(t, list)
	items := list.(api.ListAgents200JSONResponse).Items
	if len(items) != 2 || items[0].Runtime != api.AgentRuntimeHosted || items[0].Grant == nil || *items[0].Grant != api.InvocationGrantThread ||
		items[1].Id != w.agent || items[1].Grant != nil || !items[1].LogVisible || items[1].OwnerId == nil {
		t.Fatalf("listed %+v", items)
	}
	// A page of one ends with the assistant, its cursor goes on to the
	// service account.
	first, err := w.h.ListAgents(w.byOwner, api.ListAgentsRequestObject{Params: api.ListAgentsParams{Limit: new(api.Limit(1))}})
	must(t, err)
	apitest.Answer(t, first)
	page := first.(api.ListAgents200JSONResponse)
	if len(page.Items) != 1 || page.NextCursor == nil {
		t.Fatalf("first page %+v", page)
	}
	second, err := w.h.ListAgents(w.byOwner, api.ListAgentsRequestObject{Params: api.ListAgentsParams{Cursor: page.NextCursor}})
	must(t, err)
	apitest.Answer(t, second)
	if page := second.(api.ListAgents200JSONResponse); len(page.Items) != 1 || page.Items[0].Id != w.agent || page.NextCursor != nil {
		t.Errorf("second page %+v", page)
	}
	one, err := w.h.GetAgent(w.byOwner, api.GetAgentRequestObject{AgentId: w.agent})
	must(t, err)
	apitest.Answer(t, one)
	if got := api.Agent(one.(api.GetAgent200JSONResponse)); got.Id != w.agent || got.Runtime != api.AgentRuntimeExternal || got.Askable == nil {
		t.Errorf("read %+v", got)
	}
}

// The module's errors answer as their problems: a missing row 404, a
// bad field 422, a state that clashes 409; others are left to the api.
func TestTheErrorsAnswerTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		invocations.ErrNotFound: http.StatusNotFound, invocations.ErrInvalidInput: http.StatusUnprocessableEntity,
		invocations.ErrConflict: http.StatusConflict,
	} {
		got, ok := httpapi.Status(err)
		if !ok || got != want {
			t.Errorf("%v: %d, %v", err, got, ok)
		}
	}
	if httpapi.Detail(invocations.ErrNotFound) || !httpapi.Detail(invocations.ErrConflict) {
		t.Error("only a field's or a clash's text goes out")
	}
	_, ok := httpapi.Status(errors.New("other"))
	if ok {
		t.Error("another error mapped")
	}
	if !errors.Is(invocations.ErrForbidden, identity.ErrForbidden) {
		t.Error("forbidden is identity's, which the api answers 403")
	}
}

// managedElsewhere manages one agent of the other runtime.
type managedElsewhere struct{ id uuid.UUID }

func (m managedElsewhere) WrongRuntime(_ context.Context, id uuid.UUID, _ identity.Runtime) error {
	if id == m.id {
		return identity.ErrWrongRuntime
	}
	return nil
}

// A hosted agent's envelope answers wrongRuntime to whoever manages it,
// and not found for every other id, as before (ADR 0040).
func TestTheEnvelopeOfTheOtherRuntimeAnswersWrongRuntime(t *testing.T) {
	hosted := uuid.NewV7()
	w := newWorld(t, managedElsewhere{hosted})
	for id, want := range map[uuid.UUID]error{hosted: identity.ErrWrongRuntime, uuid.NewV7(): invocations.ErrNotFound} {
		read, err := w.h.GetAgentEnvelope(w.byOwner, api.GetAgentEnvelopeRequestObject{AgentId: types.UUID(id)})
		if err == nil {
			apitest.Answer(t, read)
		}
		if !errors.Is(err, want) {
			t.Errorf("read: %v, want %v", err, want)
		}
		out, err := w.h.OptOutOfAgentEnvelope(w.byOwner, api.OptOutOfAgentEnvelopeRequestObject{AgentId: types.UUID(id)})
		if err == nil {
			apitest.Answer(t, out)
		}
		if !errors.Is(err, want) {
			t.Errorf("opt out: %v, want %v", err, want)
		}
	}
}
