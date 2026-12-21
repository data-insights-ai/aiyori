// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"net/http"
	"net/url"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// commandSources are the slash commands of the modules that are on, which
// integrations asks after its own.
func commandSources(built []module.Built, on func(string) bool) []module.SlashCommands {
	var out []module.SlashCommands
	for _, b := range built {
		if b.SlashCommands != nil && on(b.Name) {
			out = append(out, b.SlashCommands)
		}
	}
	return out
}

// runCosts is Core.RunCosts, bound late: what the assistant runs of
// workflow runs cost, from the first module that is on and provides it
// (the assistant module); without one, a run cost nothing. built is read
// when it is asked, after the modules were built.
type runCosts struct {
	built *[]module.Built
	on    func(string) bool
}

func (c runCosts) WorkflowRunCosts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]float64, error) {
	for _, b := range *c.built {
		if b.RunCosts != nil && c.on(b.Name) {
			return b.RunCosts.WorkflowRunCosts(ctx, ids)
		}
	}
	return map[uuid.UUID]float64{}, nil
}

// hostedAgents is Core.Agents, bound late as runCosts: the assistants of
// the first module that is on and provides them (the assistant module);
// without one, none.
type hostedAgents struct {
	built *[]module.Built
	on    func(string) bool
}

func (a hostedAgents) provider() module.Agents {
	for _, b := range *a.built {
		if b.Agents != nil && a.on(b.Name) {
			return b.Agents
		}
	}
	return nil
}

func (a hostedAgents) Visible(ctx context.Context) ([]module.HostedAgent, error) {
	if p := a.provider(); p != nil {
		return p.Visible(ctx)
	}
	return nil, nil
}

func (a hostedAgents) VisibleOne(ctx context.Context, id uuid.UUID) (module.HostedAgent, bool, error) {
	if p := a.provider(); p != nil {
		return p.VisibleOne(ctx, id)
	}
	return module.HostedAgent{}, false, nil
}

// webhooks is Core.Webhooks, bound late as runCosts: the webhooks of the
// first module that provides them (integrations), whether it is on or
// not, since an agent's runtime follows its webhook while integrations is
// switched off too (module.Core.Webhooks); without one, none.
type webhooks struct {
	built *[]module.Built
}

func (w webhooks) WebhooksOf(ctx context.Context, accounts []uuid.UUID) (map[uuid.UUID]module.Webhook, error) {
	for _, b := range *w.built {
		if b.Webhooks != nil {
			return b.Webhooks.WebhooksOf(ctx, accounts)
		}
	}
	return map[uuid.UUID]module.Webhook{}, nil
}

// skillsOf is Core.Skills in the api: the skills of the first module that
// provides them (the assistant module), whether it is on or not, as the
// connectors module was handed them before it was built through the core;
// nil without one.
func skillsOf(built []module.Built) module.Skills {
	for _, b := range built {
		if b.Skills != nil {
			return b.Skills
		}
	}
	return nil
}

// builtinsOf is Core.Builtins: the built-in connectors of every module
// that provides some, whether it is on or not, as the connectors module
// was handed them while the modules were built.
func builtinsOf(built []module.Built) []module.Builtin {
	var out []module.Builtin
	for _, b := range built {
		out = append(out, b.Builtins...)
	}
	return out
}

// workSkillsOf is Core.Skills in the work role, as skillsOf in the api.
func workSkillsOf(works []module.BuiltWork) module.Skills {
	for _, w := range works {
		if w.Skills != nil {
			return w.Skills
		}
	}
	return nil
}

// toolSources are the assistant tools of the modules that are on, which the
// assistant module lists and calls for its work role.
func toolSources(built []module.Built, on func(string) bool) []module.AssistantTools {
	var out []module.AssistantTools
	for _, b := range built {
		if b.AssistantTools != nil && on(b.Name) {
			out = append(out, b.AssistantTools)
		}
	}
	return out
}

// internalRoute is a module's route of the internal port (an endpoint
// With x-access internal), for the work role alone.
type internalRoute struct {
	pattern string
	handler http.Handler
}

// workPeer is the SPIFFE ID of the work role's certificate (ADR 0004).
const workPeer = "spiffe://aiyori/work"

// withInternal routes the modules' internal paths to their handlers for
// the work role alone, and everything else to public for the allowed
// peers; any other internal path is not found.
func withInternal(allowed []*url.URL, public http.Handler, routes []internalRoute) http.Handler {
	work, _ := url.Parse(workPeer)
	mux := http.NewServeMux()
	for _, r := range routes {
		mux.Handle(r.pattern, requirePeer([]*url.URL{work}, r.handler))
	}
	mux.Handle("/internal/", http.NotFoundHandler())
	mux.Handle("/", requirePeer(allowed, public))
	return mux
}

// proposalSources are the proposals of the modules that are on, which
// notify lists in Waiting for you (listProposals).
func proposalSources(built []module.Built, on func(string) bool) []waiting.Source {
	var out []waiting.Source
	for _, b := range built {
		if b.Proposals != nil && on(b.Name) {
			out = append(out, b.Proposals)
		}
	}
	return out
}

// copies is Core.Copies, bound late as webhooks: the rows of the first
// module that provides them (the assistant module), whether it is on or
// not; without one, nothing waits to be copied.
type copies struct{ built *[]module.Built }

func (c copies) provider() module.Copies {
	for _, b := range *c.built {
		if b.Copies != nil {
			return b.Copies
		}
	}
	return nil
}

func (c copies) UncopiedRules(ctx context.Context, after uuid.UUID, limit int) ([]module.CopiedRule, error) {
	if p := c.provider(); p != nil {
		return p.UncopiedRules(ctx, after, limit)
	}
	return nil, nil
}

func (c copies) UncopiedTasks(ctx context.Context, after uuid.UUID, limit int) ([]module.CopiedTask, error) {
	if p := c.provider(); p != nil {
		return p.UncopiedTasks(ctx, after, limit)
	}
	return nil, nil
}

func (c copies) MarkCopied(ctx context.Context, id uuid.UUID) error {
	if p := c.provider(); p != nil {
		return p.MarkCopied(ctx, id)
	}
	return nil
}
