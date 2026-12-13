// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// core is chat's service under a name of its own, so service can embed it
// beside the part's.
type core = chat.Service

// harness is chat's stack with records on its fakes; service is the core
// and the part as one.
type harness struct {
	*chattest.Stack
	service struct {
		*core
		*records.Service
	}
	// presences, reactions and marks set what a person's records hold.
	presences *presence.Service
	reactions *reactions.Service
	marks     *organizing.Service
}

func newHarness(t *testing.T) *harness {
	h := &harness{Stack: chattest.NewStack(t)}
	h.service.core, h.service.Service = h.Service, records.New(h.Service, h.Store)
	h.presences = presence.New(h.Service, h.Store, presence.WithLive(h.Presence, h.Live))
	h.reactions = reactions.New(h.Service, h.Store)
	h.marks = organizing.New(h.Service, h.Store)
	return h
}
