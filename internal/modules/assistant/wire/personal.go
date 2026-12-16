// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/personal"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// personalPart is what the module keeps of a person: runs, ratings and
// evaluations, AI keys, rules, skills, summaries and the tasks for them. It
// records the person and acts in nobody's name, so it erases after the
// core (module.StageData).
func personalPart(core module.Core, st APIStores, p apiParts, skillsService *skills.Service, files *workfiles.Service) module.Personal {
	return personal.Part(personal.Ports{
		Runs:      sandbox.NewRunRecords(st.Runs, heldScopeOf(core), identityOf(core), core.Identity != nil && core.Identity.Demo()),
		Feedback:  personal.FeedbackRecords{Records: feedback.NewRecords(st.Feedback), Accounts: core.Accounts()},
		AIKeys:    personal.BillingKeys{Bills: p.billing},
		AIRules:   personal.Rules{Hooks: p.rules, Events: p.events},
		Skills:    personal.OwnSkills{Skills: skillsService, Proposals: p.proposals},
		Summaries: st.Summaries, Tasks: p.tasks, Workspaces: files, RunRetention: core.RunRetention, Log: core.Logger,
	})
}

// identityOf is identity's records service, which tells the retention
// sweep which accounts are erased; nil without it, and the sweep then
// fails rather than keep the names of erased accounts unnoticed.
func identityOf(core module.Core) sandbox.Identity {
	if core.IdentityParts.Records == nil {
		return nil
	}
	return core.IdentityParts.Records
}
