// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
)

func toProposal(p proposals.Proposal) api.SkillProposal {
	out := api.SkillProposal{
		Id: types.UUID(p.ID), Scope: api.AgentScopeOf(p.Scope), Name: p.Name, Digest: p.Digest, Size: p.Size, Reason: p.Reason,
		AssistantId: types.UUID(p.AssistantID), CreatedAt: p.CreatedAt,
	}
	if p.SkillID != uuid.Nil() {
		out.SkillId = new(types.UUID(p.SkillID))
	}
	if p.Scope != skills.ScopeOrganization {
		out.OwnerId = new(types.UUID(p.OwnerID))
	}
	if p.RequestedBy != uuid.Nil() {
		out.RequestedBy = new(types.UUID(p.RequestedBy))
	}
	return out
}
