// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// A job without its ids fails, so River tries it again.
func TestAHearingWithoutItsIdsFails(t *testing.T) {
	h := integrationstest.NewHarness(t)
	for _, e := range []chat.EventType{chat.MessagePosted, chat.InteractionAnswered} {
		if err := h.Webhooks.Hears()[module.CoreEvent(e)](t.Context(), []byte(`{"channelId":"0195f0a0-0000-7000-8000-000000000000"}`)); err == nil {
			t.Errorf("%s without its message was taken", e)
		}
	}
}
