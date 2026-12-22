// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	answerjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi/moduletools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/personal"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	assistantredis "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/redis"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/review"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// APIStores are where the module keeps its data in the api, each as the
// ports that read and write it; the work role builds its own on the
// schema.
type APIStores struct {
	// Assistants keeps the assistants and their settings and tells
	// everyone signed in of a change.
	Assistants assistant.Store
	Runs       RunStore
	Grants     GrantStore
	Settings   SettingStore
	Previews   review.Store
	Skills     skills.Store
	Proposals  proposals.Store
	Billing    billing.Store
	Spend      billing.Spend
	// Hooks keeps the hooks and confirmations; a decided one resumes its
	// answer on resume.
	Hooks      func(resume postgres.ResumeQueue) hooks.Store
	Feedback   FeedbackStore
	EventRules rules.Store
	Tasks      tasks.Store
	Summaries  SummaryStore
	Workspaces workfiles.Store
	Commands   workfiles.CommandRuns
	Inputs     InputStore
	Outputs    sandbox.OutputRuns
	// Copies are the event rules and recurring tasks the upgrade to 0.5.0
	// copies into workflows (module.Provides.Copies); nil, none.
	Copies module.Copies
}

// RunStore reads the runs: a command's, a run's for the internal routes,
// a person's for their export, and what workflow runs' steps cost.
type RunStore interface {
	runs.Runs
	// What workflow runs' steps cost, which the module provides to the
	// core (module.Provides.RunCosts).
	module.RunCosts
	moduletools.Runs
	workfiles.Runs
	sandbox.RunHistory
}

// GrantStore keeps the runs' tool grants: the api writes one as it queues
// an answer, its internal routes read them.
type GrantStore interface {
	answerjobs.Granter
	moduletools.Grants
	workfiles.Grants
}

// SettingStore reads an assistant's switches for the internal routes.
type SettingStore interface {
	moduletools.Settings
	workfiles.Settings
}

// FeedbackStore keeps the ratings and evaluations, and a person's for
// their export.
type FeedbackStore interface {
	feedback.Store
	feedback.History
}

// SummaryStore keeps the conversations' summaries, a person's for their
// export, and forgets those a changed message is in.
type SummaryStore interface {
	summaries.Summaries
	personal.Summaries
	ForgetMessage(ctx context.Context, messageID uuid.UUID) (int, error)
}

// InputStore tells the internal routes who asked for a running run, for
// its input files and its key.
type InputStore interface {
	sandbox.InputRuns
	sandbox.KeyRuns
}

// APIStoresOf builds the stores on the core; wiretest passes in-memory
// ones.
type APIStoresOf func(core module.Core) APIStores

// postgresStores are the api's stores on the schema and Redis: a change
// goes into the outbox in its transaction and wakes the relay; the
// summaries' and workspaces' removals keep what legal holds cover.
func postgresStores(core module.Core) APIStores {
	tell := postgres.WithOutbox(core.Events)
	plain := postgres.NewStore(core.Pool)
	inputs := postgres.NewScriptInputs(core.Pool)
	var heldAmong postgres.HeldAmong
	if core.ChatParts.Records != nil {
		heldAmong = core.ChatParts.Records.HeldAmong
	}
	workspaces := postgres.NewWorkspaces(core.Pool, heldScopeOf(core))
	return APIStores{
		Assistants: postgres.NewStore(core.Pool, tell), Runs: plain, Grants: plain, Settings: plain, Previews: plain,
		Skills: postgres.NewSkills(core.Pool, tell), Proposals: postgres.NewSkillProposals(core.Pool, tell),
		Billing: postgres.NewBilling(core.Pool, tell), Spend: assistantredis.NewSpend(core.Redis, assistantredis.Prefix),
		Hooks: func(resume postgres.ResumeQueue) hooks.Store {
			return postgres.NewHooks(core.Pool, core.Events, resume)
		},
		Feedback: postgres.NewFeedback(core.Pool, tell), EventRules: postgres.NewEventRules(core.Pool, tell),
		Tasks: postgres.NewTasks(core.Pool, core.Events), Summaries: postgres.NewSummaries(core.Pool, heldAmong),
		Workspaces: workspaces, Commands: workspaces, Inputs: inputs, Outputs: postgres.NewRunOutputs(core.Pool),
		Copies: postgres.NewCopies(core.Pool, time.Now),
	}
}

// heldScopeOf is what legal holds keep by conversation and person, read
// by the removals that keep it (workspaces, runs); nil without chat's
// records, and those removals then refuse.
func heldScopeOf(core module.Core) sandbox.Holds {
	if core.ChatParts.Records == nil {
		return nil
	}
	return core.ChatParts.Records.HeldScope
}
