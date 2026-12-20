// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"encoding/json/v2"
	"errors"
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
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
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
	h       http.Handler
	writer  *skills.Service
	service *proposals.Service
	as      *uuid.UUID
	// scopes are the key's the caller uses; nil for a browser session.
	scopes               []string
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
			status, ok = notifytest.ProposalStatus(err)
		}
		if !ok && errors.Is(err, identity.ErrForbidden) {
			status, ok = http.StatusForbidden, true
		}
		if !ok {
			status = http.StatusInternalServerError
		}
		apitest.Error(w, err, status)
	}
	h := httpapi.NewHandlers(nil, httpapi.Parts{Skills: r.writer, Proposals: r.service})
	strict := api.NewStrictHandlerWithOptions(all{Handlers: h, ProposalsAPI: notifytest.ProposalHandlers(h.Proposals())}, nil,
		api.StrictHTTPServerOptions{ResponseErrorHandlerFunc: problem, RequestErrorHandlerFunc: problem})
	routes := apitest.Routes(t, strict)
	r.h = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		p := identity.Principal{UserID: *r.as, Role: identity.RoleMember, SessionID: uuid.NewV7()}
		if r.scopes != nil {
			p = identity.Principal{UserID: *r.as, Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: r.scopes}
		}
		ctx := identity.WithPrincipal(req.Context(), p)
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
	return "/proposals/" + p.ID.String()
}

// Someone who may not write the skill learns nothing of its proposals:
// they are not listed, and every operation on one is 404.
func TestAProposalIsHiddenFromWhoeverMayNotWriteTheSkill(t *testing.T) {
	r := newProposalRig(t)
	path := r.propose(t, r.ownSkill(t).ID, "Name who decided.\n")
	r.as = &r.other
	if list := decode[api.ProposalList](t, do(t, r.h, http.MethodGet, "/proposals?kind=skill", nil), http.StatusOK); len(list.Items) != 0 {
		t.Errorf("listed to another person: %+v", list.Items)
	}
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, path, nil},
		{http.MethodPost, path + "/acceptance", edits(api.SkillProposalAcceptance{})},
		{http.MethodPost, path + "/rejection", nil},
	} {
		if rec := do(t, r.h, c.method, c.path, c.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s by another person: %d, want 404", c.method, c.path, rec.Code)
		}
	}
	r.as = &r.person
	list := decode[api.ProposalList](t, do(t, r.h, http.MethodGet, "/proposals?kind=skill", nil), http.StatusOK)
	if len(list.Items) != 1 || list.Items[0].Kind != "skill" || list.Items[0].ProposedBy.String() != r.agent.String() || list.Items[0].ChannelId != nil {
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
	got := as[api.SkillProposalDetails](t, decode[api.Proposal](t, do(t, r.h, http.MethodGet, path, nil), http.StatusOK).Details)
	if got.SkillDigest == nil || *got.SkillDigest != skill.Digest || len(got.Files) != 1 || got.Files[0].Current == nil || got.Files[0].Proposed == nil {
		t.Fatalf("details %+v", got)
	}
	accept := func(body api.SkillProposalAcceptance) *httptest.ResponseRecorder {
		return do(t, r.h, http.MethodPost, path+"/acceptance", edits(body))
	}
	stale := "sha256:" + strings.Repeat("0", 64)
	if rec := accept(api.SkillProposalAcceptance{SkillDigest: &stale}); rec.Code != http.StatusConflict {
		t.Errorf("a stale digest: %d %s, want 409", rec.Code, rec.Body)
	}
	broken := []api.SkillFile{{Path: "SKILL.md", Content: []byte("no frontmatter")}}
	rec := accept(api.SkillProposalAcceptance{SkillDigest: &skill.Digest, Files: &broken})
	refused := decode[api.ProposalRefusedProblem](t, rec, http.StatusUnprocessableEntity)
	if refused.Reason == nil || *refused.Reason != string(api.SkillProblemReasonFrontmatter) {
		t.Errorf("edited files off the format: %+v", refused)
	}
	outcome := decode[api.ProposalOutcome](t, accept(api.SkillProposalAcceptance{SkillDigest: &skill.Digest}), http.StatusOK)
	accepted := as[api.SkillDetails](t, outcome.Details)
	if outcome.Kind != "skill" || accepted.Skill.Id.String() != skill.ID.String() || !accepted.Skill.Approved ||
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
	if list := decode[api.ProposalList](t, do(t, r.h, http.MethodGet, "/proposals", nil), http.StatusOK); len(list.Items) != 0 {
		t.Errorf("after both: %+v", list.Items)
	}
}

// A key with the skills' scopes reaches their proposals as before
// /proposals: it lists with skill:read and decides only with skill:write;
// the proposals' scopes stand in for both.
func TestAKeyDecidesAProposalWithSkillWriteOrTheProposalsScope(t *testing.T) {
	r := newProposalRig(t)
	skill := r.ownSkill(t).ID
	first := r.propose(t, skill, "Name who decided.\n")
	r.scopes = []string{identity.ScopeSkillRead}
	if list := decode[api.ProposalList](t, do(t, r.h, http.MethodGet, "/proposals", nil), http.StatusOK); len(list.Items) != 1 {
		t.Errorf("listed with skill:read: %+v", list.Items)
	}
	if rec := do(t, r.h, http.MethodPost, first+"/rejection", nil); rec.Code != http.StatusForbidden {
		t.Errorf("rejected without skill:write: %d", rec.Code)
	}
	r.scopes = []string{identity.ScopeSkillWrite}
	if rec := do(t, r.h, http.MethodPost, first+"/rejection", nil); rec.Code != http.StatusNoContent {
		t.Errorf("rejected with skill:write: %d %s", rec.Code, rec.Body)
	}
	r.scopes = nil
	second := r.propose(t, skill, "Name who asked.\n")
	r.scopes = []string{identity.ScopeProposalsRead, identity.ScopeProposalsWrite}
	if list := decode[api.ProposalList](t, do(t, r.h, http.MethodGet, "/proposals", nil), http.StatusOK); len(list.Items) != 1 {
		t.Errorf("listed with the proposals' scope: %+v", list.Items)
	}
	if rec := do(t, r.h, http.MethodPost, second+"/rejection", nil); rec.Code != http.StatusNoContent {
		t.Errorf("rejected with the proposals' scope: %d %s", rec.Code, rec.Body)
	}
}

// edits is an acceptance with the kind's edits.
func edits(v any) map[string]any {
	return map[string]any{"edits": v}
}

// as reads a proposal's details as the kind's own type.
func as[T any](t *testing.T, details map[string]any) T {
	t.Helper()
	raw, err := json.Marshal(details)
	var out T
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}
