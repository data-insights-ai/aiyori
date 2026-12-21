// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// An admin reads the caps with the asker's and the conversation's
// invocation of the last hour; a member does not.
func TestAnAdminReadsTheCapsWithTheirUse(t *testing.T) {
	w := newWorld(t)
	got, err := w.h.GetAgentInvocationUse(w.byAdmin, api.GetAgentInvocationUseRequestObject{})
	must(t, err)
	apitest.Answer(t, got)
	use := got.(api.GetAgentInvocationUse200JSONResponse)
	if use.InvocationsPerAskerPerHour != 30 || len(use.Askers) != 1 || use.Askers[0].Used != 1 ||
		len(use.Channels) != 1 || use.Channels[0].Id != w.channel {
		t.Fatalf("use %+v", use)
	}
	refused, err := w.h.GetAgentInvocationUse(w.byAda, api.GetAgentInvocationUseRequestObject{})
	apitest.Answer(t, refused)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
}
