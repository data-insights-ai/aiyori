// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reactions_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
)

// core is chat's service under a name of its own, so service can embed it
// beside the part's.
type core = chat.Service

// harness is chat's stack with reactions on its fakes; service is the
// core and the part as one.
type harness struct {
	*chattest.Stack
	service struct {
		*core
		*reactions.Service
	}
}

func newHarness(t *testing.T) *harness {
	h := &harness{Stack: chattest.NewStack(t)}
	h.service.core, h.service.Service = h.Service, reactions.New(h.Service, h.Store)
	return h
}
