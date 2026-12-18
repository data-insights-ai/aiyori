// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package envelopes_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/envelopes"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
)

// A message one hop short of chat.MaxAgentDepth may still fire; one at
// it fires nothing more.
func TestAMessageTooDeepFiresNothing(t *testing.T) {
	if envelopes.TooDeep(chat.MaxAgentDepth - 1) {
		t.Error("a message one hop short of the limit fires nothing")
	}
	if !envelopes.TooDeep(chat.MaxAgentDepth) {
		t.Error("a message at the limit fires")
	}
}

// Fire takes only an integration's trigger and asks nothing before it
// refuses another; a call already gone is delivered without a word.
func TestFireTakesOnlyAnIntegrationsTriggerAndAGoneCallIsDelivered(t *testing.T) {
	s := envelopes.New(envelopes.Ports{Store: gone{}})
	ok, err := s.Fire(t.Context(), envelopes.Firing{ID: uuid.NewV7(), Trigger: calllog.TriggerMention})
	if err == nil || ok {
		t.Errorf("a mention fired: %t, %v", ok, err)
	}
	if err := s.Delivered(t.Context(), uuid.NewV7(), true); err != nil {
		t.Errorf("a call gone: %v", err)
	}
}

// gone is a store that has no invocation; nothing else is asked of it.
type gone struct{ envelopes.Store }

func (gone) Invocation(context.Context, uuid.UUID) (calllog.Invocation, error) {
	return calllog.Invocation{}, refusals.ErrNotFound
}
