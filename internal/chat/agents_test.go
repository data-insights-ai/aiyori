// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Aiyori's A2A client and its server read the hops under one key of
// Aiyori's own, which no other agent's metadata claims by accident.
func TestHopsAreAiyorisMetadata(t *testing.T) {
	if chat.AgentHopsKey != "aiyori.hops" {
		t.Errorf("AgentHopsKey %q, want aiyori.hops", chat.AgentHopsKey)
	}
}
