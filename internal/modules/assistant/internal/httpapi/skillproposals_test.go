// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
)

const summarize = "---\nname: summarize\ndescription: Summarize a thread.\n---\nSummarize the thread in three points.\n"

// noAssistants manages no assistant: these skills are people's.
type noAssistants struct{}

func (noAssistants) Managed(context.Context, uuid.UUID) (assistant.Assistant, error) {
	return assistant.Assistant{}, assistant.ErrForbidden
}

func (noAssistants) OwnerOf(context.Context, uuid.UUID) (*uuid.UUID, error) { return nil, nil }

// proposalRig serves the skills' and proposals' operations to whoever
// as names, in a browser session.
type proposalRig struct {
	h                    http.Handler
	writer               *skills.Service
	service              *proposals.Service
	as                   *uuid.UUID
	person, other, agent uuid.UUID
}

func newProposalRig(t *testing.T) *proposalRig {
	t.Helper()
	store := assistanttest.NewSkills()
	r := &proposalRig{person: uuid.NewV7(), other: uuid.NewV7(), agent: uuid.NewV7()}
	r.as = &r.person
	r.writer = skills.NewService(skills.Ports{Store: store, Assistants: noAssistants{}})
	r.service = proposals.NewService(proposals.Ports{
		Store: assistanttest.NewSkillProposals(), Skills: store, Writer: r.writer, Audit: &audittest.Recorder{},
	})
	problem := func(w http.ResponseWriter, _ *http.Request, err error) {
		status, ok := httpapi.Status(err)
		if !ok {
			status = http.StatusInternalServerError
		}
		apitest.Error(w, err, status)
	}
	strict := api.NewStrictHandlerWithOptions(all{Handlers: httpapi.NewHandlers(nil, httpapi.Parts{Skills: r.writer, Proposals: r.service})}, nil,
		api.StrictHTTPServerOptions{ResponseErrorHandlerFunc: problem, RequestErrorHandlerFunc: problem})
	routes := apitest.Routes(t, strict)
	r.h = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := identity.WithPrincipal(req.Context(), identity.Principal{UserID: *r.as, Role: identity.RoleMember, SessionID: uuid.NewV7()})
		routes.ServeHTTP(w, req.WithContext(ctx))
	})
	return r
}

func (r *proposalRig) ctx(t *testing.T) context.Context {
	return identity.WithPrincipal(t.Context(), identity.Principal{UserID: r.person, Role: identity.RoleMember, SessionID: uuid.NewV7()})
}

// ownSkill is the person's approved skill summarize.
func (r *proposalRig) ownSkill(t *testing.T) skills.View {
	t.Helper()
	v, err := r.writer.Create(r.ctx(t), skills.NewSkill{Scope: skills.ScopePerson, Files: []skills.File{{Path: "SKILL.md", Content: []byte(summarize)}}})
	if err == nil {
		v, err = r.writer.Approve(r.ctx(t), v.ID, v.Digest)
	}
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// propose stores a run's change of the skill, as the work role does.
func (r *proposalRig) propose(t *testing.T, skill uuid.UUID, body string) string {
	t.Helper()
	p, err := r.service.ProposeSkill(t.Context(), runs.SkillProposal{
		SkillID: skill, Files: []runs.ProposedFile{{Path: "SKILL.md", Content: summarize + body}},
		Reason: "Ada asked who decided.", AssistantID: r.agent, RequestedBy: r.person, RunID: uuid.NewV7(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return "/skill-proposals/" + p.ID.String()
}

// Someone who may not write the skill learns nothing of its proposals:
// they are not listed, and every operation on one is 404.
func TestAProposalIsHiddenFromWhoeverMayNotWriteTheSkill(t *testing.T) {
	r := newProposalRig(t)
	path := r.propose(t, r.ownSkill(t).ID, "Name who decided.\n")
	r.as = &r.other
	if list := decode[api.SkillProposalList](t, do(t, r.h, http.MethodGet, "/skill-proposals", nil), http.StatusOK); len(list.Items) != 0 {
		t.Errorf("listed to another person: %+v", list.Items)
	}
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, path, nil},
		{http.MethodPost, path + "/acceptance", api.SkillProposalAcceptance{}},
		{http.MethodPost, path + "/rejection", nil},
	} {
		if rec := do(t, r.h, c.method, c.path, c.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s by another person: %d, want 404", c.method, c.path, rec.Code)
		}
	}
	r.as = &r.person
	if list := decode[api.SkillProposalList](t, do(t, r.h, http.MethodGet, "/skill-proposals", nil), http.StatusOK); len(list.Items) != 1 {
		t.Errorf("listed to the skill's person: %+v", list.Items)
	}
}

// Accepting checks the digest compared and the files as edited; a stale
// digest is 409 and files off the format 422, and neither ends the
// proposal. Accepted, the skill holds the files and the proposal is gone.
func TestAProposalIsComparedAcceptedOrRejectedThroughTheAPI(t *testing.T) {
	r := newProposalRig(t)
	skill := r.ownSkill(t)
	path := r.propose(t, skill.ID, "Name who decided.\n")
	got := decode[api.SkillProposalDetails](t, do(t, r.h, http.MethodGet, path, nil), http.StatusOK)
	if got.SkillDigest == nil || *got.SkillDigest != skill.Digest || len(got.Files) != 1 || got.Files[0].Current == nil || got.Files[0].Proposed == nil {
		t.Fatalf("details %+v", got)
	}
	accept := func(body api.SkillProposalAcceptance) *httptest.ResponseRecorder {
		return do(t, r.h, http.MethodPost, path+"/acceptance", body)
	}
	stale := "sha256:" + strings.Repeat("0", 64)
	if rec := accept(api.SkillProposalAcceptance{SkillDigest: &stale}); rec.Code != http.StatusConflict {
		t.Errorf("a stale digest: %d %s, want 409", rec.Code, rec.Body)
	}
	broken := []api.SkillFile{{Path: "SKILL.md", Content: []byte("no frontmatter")}}
	rec := accept(api.SkillProposalAcceptance{SkillDigest: &skill.Digest, Files: &broken})
	refused := decode[api.SkillRefused](t, rec, http.StatusUnprocessableEntity)
	if refused.Reason != api.SkillProblemReasonFrontmatter {
		t.Errorf("edited files off the format: %+v", refused)
	}
	accepted := decode[api.SkillDetails](t, accept(api.SkillProposalAcceptance{SkillDigest: &skill.Digest}), http.StatusOK)
	if accepted.Skill.Id.String() != skill.ID.String() || !accepted.Skill.Approved ||
		accepted.Body != "Summarize the thread in three points.\nName who decided.\n" {
		t.Errorf("accepted %+v %q", accepted.Skill, accepted.Body)
	}
	if rec := do(t, r.h, http.MethodGet, path, nil); rec.Code != http.StatusNotFound {
		t.Errorf("an accepted proposal: %d, want 404", rec.Code)
	}
	other := r.propose(t, skill.ID, "Name who decided.\nAnd when.\n")
	if rec := do(t, r.h, http.MethodPost, other+"/rejection", nil); rec.Code != http.StatusNoContent {
		t.Errorf("reject: %d %s", rec.Code, rec.Body)
	}
	if list := decode[api.SkillProposalList](t, do(t, r.h, http.MethodGet, "/skill-proposals", nil), http.StatusOK); len(list.Items) != 0 {
		t.Errorf("after both: %+v", list.Items)
	}
}

// A key reads proposals with skill:read and decides them only with
// skill:write; every operation is open to keys, so MCP decides too (ADR
// 0009): the scopes middleware applies what the contract says here.
func TestAKeyDecidesAProposalOnlyWithSkillWrite(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]map[string]string{
		"/skill-proposals":                         {http.MethodGet: identity.ScopeSkillRead},
		"/skill-proposals/{proposalId}":            {http.MethodGet: identity.ScopeSkillRead},
		"/skill-proposals/{proposalId}/acceptance": {http.MethodPost: identity.ScopeSkillWrite},
		"/skill-proposals/{proposalId}/rejection":  {http.MethodPost: identity.ScopeSkillWrite},
	} {
		item := spec.Paths.Find(path)
		if item == nil {
			t.Fatalf("no %s", path)
		}
		for method, scope := range want {
			op := item.GetOperation(method)
			if got := api.Scope(method, op); got != scope || op.Extensions["x-api-key"] == false {
				t.Errorf("%s %s needs %s (keys %v), want %s for keys", method, path, got, op.Extensions["x-api-key"], scope)
			}
		}
	}
}
