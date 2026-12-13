// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
)

// channelToken connects the agent server for the world's channel with token.
func (w *world) channelToken(token string) connectors.TokenConnection {
	return connectors.TokenConnection{ServerID: w.server.ID, Side: connectors.SideChannel, OwnerID: w.channel, Token: token}
}

// withAgent adds the outside agent "travel" (A2A, a token) to the catalog,
// bound to the channel, and a runtime whose A2A client is agents.
func (w *world) withAgent() (*connectorstest.Remote, *connectors.Runtime) {
	w.t.Helper()
	srv, err := w.service.CreateServer(w.admin, connectors.NewServer{
		Name: "travel", Title: "Travel", URL: "https://travel.example", Kind: connectors.KindA2A, Auth: connectors.AuthToken,
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.server = srv
	w.bind(w.ada, connectors.ScopeChannel, w.channel)
	agents := &connectorstest.Remote{ToolList: []connectors.RemoteTool{{Name: "send_message"}}, Result: connectors.RemoteResult{Texts: []string{"Booked."}}}
	return agents, connectors.NewRuntime(w.store, connectorstest.Sealer{}, w.remote, agents, w.remote.TokenClient(), func() time.Time { return w.now })
}

// A channel's manager enters the agent's credential once: it is sealed
// like a sign-in's tokens, never returned, audited without it, and the
// channel's runs call the agent with it, one hop deeper than the run.
func TestAnAgentIsCalledWithTheSidesCredential(t *testing.T) {
	w := newWorld(t)
	agents, rt := w.withAgent()
	run := connectors.Run{AssistantID: uuid.NewV7(), ChannelID: w.channel}
	if tools, _ := toolsOf(rt.Tools(t.Context(), run)); len(tools) != 0 {
		t.Fatalf("offered before it was connected: %+v", tools)
	}
	if _, err := w.service.ConnectWithToken(w.admin, connectors.TokenConnection{ServerID: w.server.ID, Side: connectors.SidePerson, Token: " "}); err == nil {
		t.Error("an empty credential was taken")
	}
	bob, _ := session(identity.RoleMember)
	if _, err := w.service.ConnectWithToken(bob, w.channelToken("k")); !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("someone else connected the channel: %v", err)
	}
	c, err := w.service.ConnectWithToken(w.ada, w.channelToken("agent-key"))
	if err != nil || c.Sealed != nil || c.Side != connectors.SideChannel || c.OwnerID != w.channel {
		t.Fatalf("connection %+v: %v", c, err)
	}
	if actions := w.audit.Actions(); actions[len(actions)-1] != audit.ConnectorConnected {
		t.Errorf("audit %v", actions)
	}
	for _, e := range w.audit.Entries() {
		for _, v := range e.Details {
			if v == "agent-key" {
				t.Errorf("the credential is in the audit log: %+v", e)
			}
		}
	}
	tools, err := toolsOf(rt.Tools(t.Context(), run))
	if err != nil || len(tools) != 1 || tools[0].Name != "travel__send_message" || !tools[0].Writes {
		t.Fatalf("tools %+v: %v", tools, err)
	}
	run.AgentDepth = 1
	res, err := rt.Call(t.Context(), run, tools[0], map[string]any{"message": "Book"}, false)
	if err != nil || res.Texts[0] != "Booked." || res.ConnectionID != c.ID {
		t.Fatalf("result %+v: %v", res, err)
	}
	if call := agents.Calls[0]; call.Token != "agent-key" || call.Depth != 2 {
		t.Errorf("call %+v", call)
	}
	if len(w.remote.Calls) != 0 {
		t.Errorf("the MCP client was called: %+v", w.remote.Calls)
	}
}

// A run as deep as MaxAgentDepth is offered no agent and calls none, so
// agents that call Aiyori back stop; MCP servers stay offered.
func TestADeepRunHandsNothingOn(t *testing.T) {
	w := newWorld(t)
	agents, rt := w.withAgent()
	if _, err := w.service.ConnectWithToken(w.ada, w.channelToken("k")); err != nil {
		t.Fatal(err)
	}
	run := connectors.Run{AssistantID: uuid.NewV7(), ChannelID: w.channel, AgentDepth: chat.MaxAgentDepth}
	if tools, _ := toolsOf(rt.Tools(t.Context(), run)); len(tools) != 0 {
		t.Errorf("offered at the deepest: %+v", tools)
	}
	tool := connectors.Tool{Name: "travel__send_message", ServerID: w.server.ID, Server: "travel", Remote: "send_message"}
	if _, err := rt.Call(t.Context(), run, tool, map[string]any{"message": "x"}, false); err == nil || len(agents.Calls) != 0 {
		t.Errorf("called at the deepest: %v %+v", err, agents.Calls)
	}
}

// What does not fit an agent is refused when it is added or connected:
// OAuth for an agent, a client or scopes without OAuth, a built-in
// connector, which comes with Aiyori, a credential for a server that signs
// in with OAuth; an agent imports no skills.
func TestAnAgentsEntryIsChecked(t *testing.T) {
	w := newWorld(t)
	for name, in := range map[string]connectors.NewServer{
		"oauth agent":        {Name: "a", Title: "A", URL: "https://a.example", Kind: connectors.KindA2A, Auth: connectors.AuthOAuth},
		"unknown protocol":   {Name: "b", Title: "B", URL: "https://b.example", Kind: "acp", Auth: connectors.AuthNone},
		"client with token":  {Name: "c", Title: "C", URL: "https://c.example", Auth: connectors.AuthToken, ClientID: "x"},
		"scopes without one": {Name: "d", Title: "D", URL: "https://d.example", Auth: connectors.AuthNone, Scopes: []string{"x"}},
		"built in":           {Name: "e", Title: "E", URL: "https://e.example", Kind: connectors.KindBuiltin, Auth: connectors.AuthNone},
	} {
		if _, err := w.service.CreateServer(w.admin, in); !errors.Is(err, connectors.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	organization := connectors.TokenConnection{ServerID: w.server.ID, Side: connectors.SideOrganization, Token: "k"}
	if _, err := w.service.ConnectWithToken(w.admin, organization); !errors.Is(err, connectors.ErrInvalidInput) {
		t.Errorf("a credential for an OAuth server: %v", err)
	}
	_, rt := w.withAgent()
	c := w.bind(w.ada, connectors.ScopePerson, w.adaID)
	p, _ := identity.PrincipalFrom(w.ada)
	im := w.importerOn(rt, &stored{}, callers{w.adaID: p})
	if err := im.Import(t.Context(), c.ID, w.adaID, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.store.Connector(t.Context(), c.ID); got.Import.Problem != connectors.ProblemNoSkills {
		t.Errorf("import %+v", got.Import)
	}
}

// A run whose assistant's owner limited it to other connectors is told
// the agent is restricted, never signed in to it, and calls it not at
// all; limited to it, the run gets it as before.
func TestALimitedRunNeitherListsNorCallsAnotherConnector(t *testing.T) {
	w := newWorld(t)
	agents, rt := w.withAgent()
	if _, err := w.service.ConnectWithToken(w.ada, w.channelToken("agent-key")); err != nil {
		t.Fatal(err)
	}
	free := connectors.Run{AssistantID: uuid.NewV7(), ChannelID: w.channel}
	tools, err := toolsOf(rt.Tools(t.Context(), free))
	if err != nil || len(tools) != 1 {
		t.Fatalf("tools %+v: %v", tools, err)
	}
	limited := free
	limited.Limited, limited.Only = true, []uuid.UUID{uuid.NewV7()}
	offer, err := rt.Tools(t.Context(), limited)
	if err != nil || len(offer.Tools) != 0 || len(offer.Missing) != 1 || !offer.Missing[0].Restricted || offer.Missing[0].Title != "Travel" {
		t.Fatalf("limited offer %+v: %v", offer, err)
	}
	if _, err := rt.Call(t.Context(), limited, tools[0], map[string]any{"message": "Book"}, false); err == nil || len(agents.Calls) != 0 {
		t.Errorf("a limited run called the agent: %v, %d calls", err, len(agents.Calls))
	}
	limited.Only = []uuid.UUID{w.server.ID}
	if tools, err := toolsOf(rt.Tools(t.Context(), limited)); err != nil || len(tools) != 1 {
		t.Errorf("limited to it: %+v %v", tools, err)
	}
}
