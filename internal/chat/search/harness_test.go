// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// core is chat's service under a name of its own, so service can embed it
// beside the search's.
type core = chat.Service

// harness is chat's stack with the search on its fakes; service is the
// core and the part as one.
type harness struct {
	*chattest.Stack
	service struct {
		*core
		*search.Service
	}
}

func newHarness(t *testing.T, opts ...search.Option) *harness {
	h := &harness{Stack: chattest.NewStack(t)}
	h.service.core, h.service.Service = h.Service, search.New(h.Service, h.Store, opts...)
	return h
}
