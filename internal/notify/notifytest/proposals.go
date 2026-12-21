// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notifytest

import (
	notifyhttp "github.com/data-insights-ai/aiyori/internal/notify/httpapi"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// ProposalHandlers answer listProposals, getProposal and the decisions on
// a module's sources, as notify does in the api, for the module's
// handler tests.
func ProposalHandlers(sources ...waiting.Source) *ProposalsAPI {
	w := waiting.New()
	w.SetSources(func() []waiting.Source { return sources })
	return notifyhttp.NewHandlers(notifyhttp.Parts{Waiting: w})
}

// ProposalsAPI is notify's handlers, under a name a test server can embed
// beside a module's Handlers.
type ProposalsAPI = notifyhttp.Handlers

// ProposalStatus maps notify's errors of the proposals to their HTTP
// status, as the api does.
func ProposalStatus(err error) (int, bool) { return notifyhttp.Status(err) }
