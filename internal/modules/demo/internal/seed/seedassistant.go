// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package seed

import (
	"context"
	"net/http"
	"net/url"
	"slices"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// assistantWithSkill makes the organization's assistant on the first
// model whose key is in place (the scripted one without an AI key), an
// approved skill of the organization, and a rule hook that asks before
// the assistant reacts, so a confirmation can be tried.
func (s *seeder) assistantWithSkill(ctx context.Context) error {
	admin := s.admin().key
	var list api.AgentList
	if err := s.do(ctx, call{method: http.MethodGet, path: "/agents?limit=200", out: &list, as: admin}); err != nil {
		return err
	}
	if i := slices.IndexFunc(list.Items, func(a api.Agent) bool {
		return a.Runtime == api.AgentRuntimeHosted && a.DisplayName == s.text.Assistant.Name
	}); i >= 0 {
		s.assistant = list.Items[i].Id.String()
	} else if err := s.createAssistant(ctx); err != nil {
		return err
	}
	if err := s.skill(ctx); err != nil {
		return err
	}
	return s.hook(ctx)
}

func (s *seeder) createAssistant(ctx context.Context) error {
	admin := s.admin().key
	var models api.AssistantModelList
	if err := s.do(ctx, call{method: http.MethodGet, path: "/assistant-models", out: &models, as: admin}); err != nil {
		return err
	}
	i := slices.IndexFunc(models.Items, func(m api.AssistantModel) bool { return m.Keyed && m.Priced })
	if i < 0 {
		return redact.Safe("demo: no priced model has a key; set AI_PROVIDER=scripted or an AI key")
	}
	req := api.AgentRequest{
		Runtime: api.AgentRuntimeHosted, DisplayName: s.text.Assistant.Name, Owner: api.AgentOwnerOrganization,
		Hosted: &api.HostedAgentSettings{Instructions: &s.text.Assistant.Instructions, Provider: models.Items[i].Provider, Model: models.Items[i].Id},
	}
	var created api.Agent
	if err := s.do(ctx, call{method: http.MethodPost, path: "/agents", body: req, out: &created, as: admin}); err != nil {
		return err
	}
	s.assistant = created.Id.String()
	return nil
}

// skill uploads and approves the organization's skill, once.
func (s *seeder) skill(ctx context.Context) error {
	admin := s.admin().key
	var list api.SkillList
	if err := s.do(ctx, call{method: http.MethodGet, path: "/skills?scope=organization", out: &list, as: admin}); err != nil {
		return err
	}
	if slices.ContainsFunc(list.Items, func(sk api.Skill) bool { return sk.Name == skillName }) {
		return nil
	}
	upload := api.SkillUpload{Scope: api.SkillScopeOrganization, Files: &[]api.SkillFile{{Path: "SKILL.md", Content: []byte(s.text.Skill)}}}
	var created api.Skill
	if err := s.do(ctx, call{method: http.MethodPost, path: "/skills", body: upload, out: &created, as: admin}); err != nil {
		return err
	}
	approve := call{method: http.MethodPost, path: "/skills/" + created.Id.String() + "/approval", body: api.SkillApproval{Digest: created.Digest}, as: admin}
	err := s.do(ctx, approve)
	return err
}

// hook asks the person before the assistant reacts, once.
func (s *seeder) hook(ctx context.Context) error {
	admin := s.admin().key
	query := url.Values{"scope": {string(api.AssistantHookScopeAssistant)}, "ownerId": {s.assistant}}
	var list api.AssistantHookList
	if err := s.do(ctx, call{method: http.MethodGet, path: "/assistant-hooks?" + query.Encode(), out: &list, as: admin}); err != nil {
		return err
	}
	if slices.ContainsFunc(list.Items, func(h api.AssistantHook) bool { return h.Name == s.text.Hook }) {
		return nil
	}
	owner, err := parseID(s.assistant)
	if err != nil {
		return err
	}
	req := api.AssistantHookRequest{
		Scope: api.AssistantHookScopeAssistant, OwnerId: &owner, Name: s.text.Hook,
		Action: api.AssistantHookActionConfirm, Tools: &[]string{"react"},
	}
	err = s.do(ctx, call{method: http.MethodPost, path: "/assistant-hooks", body: req, as: admin})
	return err
}
