// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"net/http"
	"net/url"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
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
