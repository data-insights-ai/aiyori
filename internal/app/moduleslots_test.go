// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// peerRequest is a request on the internal port from the certificate of
// peer.
func peerRequest(t *testing.T, method, peer, path string) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	u, _ := url.Parse(peer)
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{URIs: []*url.URL{u}}}}
	return r
}

// A module's internal route answers the work role alone, and the work
// role reaches nothing else; web, which every browser request comes
// through, never reaches it.
func TestOnlyTheWorkRoleReachesTheModulesInternalRoutes(t *testing.T) {
	t.Parallel()
	web, _ := url.Parse("spiffe://aiyori/web")
	public := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	accepted := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	route := internalRoute{pattern: "POST /internal/runs/{id}", handler: accepted}
	h := withInternal([]*url.URL{web}, public, []internalRoute{route})
	cases := []struct {
		peer, method, path string
		want               int
	}{
		{"spiffe://aiyori/web", http.MethodGet, "/api/v1/me", http.StatusTeapot},
		{"spiffe://aiyori/web", http.MethodPost, "/internal/runs/1", http.StatusForbidden},
		{workPeer, http.MethodPost, "/internal/runs/1", http.StatusAccepted},
		{workPeer, http.MethodGet, "/api/v1/me", http.StatusForbidden},
		{workPeer, http.MethodGet, "/internal/other", http.StatusNotFound},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, peerRequest(t, c.method, c.peer, c.path))
		if w.Code != c.want {
			t.Errorf("%s %s %s: %d, want %d", c.peer, c.method, c.path, w.Code, c.want)
		}
	}
}

// noTexts is a source of texts that finds none.
type noTexts struct{}

func (noTexts) Kind() search.TextKind { return search.TextEntry }
func (noTexts) Scope() string         { return "" }

func (noTexts) FindTexts(context.Context, search.TextQuery) ([]search.TextHit, error) {
	return nil, nil
}

// The search asks every module that is on, and none switched off.
func TestTheSearchLeavesOutASwitchedOffModulesTexts(t *testing.T) {
	t.Parallel()
	built := []module.Built{{Name: "a", Texts: noTexts{}}, {Name: "b"}, {Name: "c", Texts: noTexts{}}}
	if got := textsOf(built, func(string) bool { return true }); len(got) != 2 {
		t.Errorf("%d sources, want 2", len(got))
	}
	if got := textsOf(built, func(name string) bool { return name != "a" }); len(got) != 1 {
		t.Errorf("%d sources with a off, want 1", len(got))
	}
}

// fixedCosts says every workflow run asked of it cost the same.
type fixedCosts float64

func (c fixedCosts) WorkflowRunCosts(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]float64, error) {
	out := map[uuid.UUID]float64{}
	for _, id := range ids {
		out[id] = float64(c)
	}
	return out, nil
}

// oneAgent hosts one assistant every caller sees; what else the
// module does is not asked.
type oneAgent struct {
	module.Agents

	hosted module.HostedAgent
}

func (a oneAgent) Visible(context.Context) ([]module.HostedAgent, error) {
	return []module.HostedAgent{a.hosted}, nil
}

func (a oneAgent) VisibleOne(_ context.Context, id uuid.UUID) (module.HostedAgent, bool, error) {
	return a.hosted, id == a.hosted.ID, nil
}

// The list of every agent shows the assistants of the module that hosts
// them while it is on, and none while it is switched off.
func TestHostedAgentsComeFromTheModuleThatIsOn(t *testing.T) {
	t.Parallel()
	helper := oneAgent{hosted: module.HostedAgent{ID: uuid.NewV7(), DisplayName: "Helper"}}
	built := []module.Built{{Name: "invocations"}, {Name: "assistant", Agents: helper}}
	on := hostedAgents{&built, func(string) bool { return true }}
	got, err := on.Visible(t.Context())
	if err != nil || len(got) != 1 || got[0] != helper.hosted {
		t.Errorf("with the assistant module on: %v %v", got, err)
	}
	one, ok, err := on.VisibleOne(t.Context(), helper.hosted.ID)
	if err != nil || !ok || one != helper.hosted {
		t.Errorf("one with the module on: %v %t %v", one, ok, err)
	}
	off := hostedAgents{&built, func(name string) bool { return name != "assistant" }}
	got, err = off.Visible(t.Context())
	if err != nil || len(got) != 0 {
		t.Errorf("with it switched off: %v %v", got, err)
	}
	_, ok, err = off.VisibleOne(t.Context(), helper.hosted.ID)
	if err != nil || ok {
		t.Errorf("one with it switched off: %t %v", ok, err)
	}
}

// hookedAccount has a webhook to one host.
type hookedAccount struct{ id uuid.UUID }

func (h hookedAccount) WebhooksOf(context.Context, []uuid.UUID) (map[uuid.UUID]module.Webhook, error) {
	return map[uuid.UUID]module.Webhook{h.id: {Host: "agent.example"}}, nil
}

// someSkills are a module's skills, told apart by name.
type someSkills struct {
	module.Skills
	name string
}

// The connectors module's skills come from the module that provides them,
// in the api and in the work role alike; without one there are none.
func TestSkillsComeFromTheModuleThatProvidesThem(t *testing.T) {
	t.Parallel()
	api := someSkills{name: "api"}
	got := skillsOf([]module.Built{{Name: "connectors"}, {Name: "assistant", Skills: api}})
	if got != api {
		t.Errorf("the api's: %v", got)
	}
	work := someSkills{name: "work"}
	got = workSkillsOf([]module.BuiltWork{{Name: "assistant", Skills: work}})
	if got != work {
		t.Errorf("the work role's: %v", got)
	}
	if skillsOf(nil) != nil || workSkillsOf(nil) != nil {
		t.Error("skills without their module")
	}
}

// someBuiltin is a module's built-in connector.
type someBuiltin struct{ module.Builtin }

// The built-in connectors are every module's that provides some.
func TestBuiltinsComeFromEveryModuleThatProvidesThem(t *testing.T) {
	t.Parallel()
	google := someBuiltin{}
	got := builtinsOf([]module.Built{{Name: "connectors"}, {Name: "google", Builtins: []module.Builtin{google}}})
	if len(got) != 1 || got[0] != google {
		t.Errorf("built-ins: %v", got)
	}
	if builtinsOf(nil) != nil {
		t.Error("built-ins without a module")
	}
}

// An agent's webhook comes from the module that provides webhooks, built
// whatever its switch says; without it no account has one.
func TestWebhooksComeFromTheModuleThatProvidesThem(t *testing.T) {
	t.Parallel()
	account := uuid.NewV7()
	built := []module.Built{{Name: "integrations", Webhooks: hookedAccount{account}}}
	got, err := webhooks{&built}.WebhooksOf(t.Context(), []uuid.UUID{account})
	if err != nil || got[account].Host != "agent.example" {
		t.Errorf("with integrations: %v %v", got, err)
	}
	var none []module.Built
	got, err = webhooks{&none}.WebhooksOf(t.Context(), []uuid.UUID{account})
	if err != nil || len(got) != 0 {
		t.Errorf("without it: %v %v", got, err)
	}
}

type standing bool

func (s standing) StandingYes(context.Context, string, []string) (bool, error) { return bool(s), nil }

// A standing yes counts only while the module that keeps the trust policy
// is on and says so.
func TestAStandingYesNeedsTheTrustPolicy(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		built []module.Built
		on    bool
		want  bool
	}{
		"allowed":   {[]module.Built{{Name: "workflows"}, {Name: "assistant", Trust: standing(true)}}, true, true},
		"refused":   {[]module.Built{{Name: "assistant", Trust: standing(false)}}, true, false},
		"off":       {[]module.Built{{Name: "assistant", Trust: standing(true)}}, false, false},
		"no module": {[]module.Built{{Name: "workflows"}}, true, false},
	} {
		got, err := trustPolicy{&c.built, func(string) bool { return c.on }}.StandingYes(t.Context(), "mail", nil)
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

// The workflows' run history reads what assistant steps cost from the
// module that provides it while that module is on; without it a run cost
// nothing.
func TestRunCostsComeFromTheModuleThatIsOn(t *testing.T) {
	t.Parallel()
	run := uuid.NewV7()
	built := []module.Built{
		{Name: "workflows"},
		{Name: "assistant", RunCosts: fixedCosts(0.5)},
	}
	got, err := runCosts{&built, func(string) bool { return true }}.WorkflowRunCosts(t.Context(), []uuid.UUID{run})
	if err != nil || got[run] != 0.5 {
		t.Errorf("with the assistant module on: %v %v", got, err)
	}
	off := runCosts{&built, func(name string) bool { return name != "assistant" }}
	got, err = off.WorkflowRunCosts(t.Context(), []uuid.UUID{run})
	if err != nil || len(got) != 0 {
		t.Errorf("with it switched off: %v %v", got, err)
	}
}

// keeping answers every upkeep run as done.
type keeping struct{ module.Upkeep }

func (keeping) KeepUp(context.Context, module.UpkeepRun) (chat.Answer, error) {
	return chat.Answer{State: chat.AnswerDone}, nil
}

func (keeping) ChannelDigest(context.Context, uuid.UUID, uuid.UUID) (module.ChannelDigest, bool, error) {
	return module.ChannelDigest{Text: "We ship on Friday."}, true, nil
}

// An upkeep runs by the module that is on; without one its run fails and
// no channel has a digest.
func TestAnUpkeepRunsByTheModuleThatIsOn(t *testing.T) {
	t.Parallel()
	built := []module.Built{{Name: "workflows"}, {Name: "assistant", Upkeep: keeping{}}}
	on := upkeep{&built, func(string) bool { return true }}
	state, err := on.KeepUp(t.Context(), module.UpkeepRun{})
	if err != nil || state.State != chat.AnswerDone {
		t.Errorf("with the assistant module on: %+v %v", state, err)
	}
	off := upkeep{&built, func(name string) bool { return name != "assistant" }}
	state, err = off.KeepUp(t.Context(), module.UpkeepRun{})
	if err != nil || state.State != chat.AnswerFailed {
		t.Errorf("with it switched off: %+v %v", state, err)
	}
	if _, found, err := off.ChannelDigest(t.Context(), uuid.NewV7(), uuid.NewV7()); err != nil || found {
		t.Errorf("a digest with it switched off: %v %v", found, err)
	}
	if err := off.EndUpkeep(t.Context(), uuid.NewV7()); err != nil {
		t.Errorf("ending with it switched off: %v", err)
	}
}
