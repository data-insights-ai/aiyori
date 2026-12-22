// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	chathttp "github.com/data-insights-ai/aiyori/internal/chat/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A call an always-allow rule let run shows its rule and where it went to
// the person the answer is for alone; another member of the channel reads
// only that a rule allowed it (docs/explanation/trust-rules.md).
func TestAReceiptsRuleAndDestinationsAreTheAskersAlone(t *testing.T) {
	asker, rule := uuid.NewV7(), uuid.NewV7()
	m := chat.MessageView{Answer: chat.Answer{State: chat.AnswerDone, For: asker, Steps: []chat.AnswerStep{
		{At: time.Now(), Tool: "my_mail_send", Rule: rule, To: "ann@example.com"},
	}}}
	own := chathttp.ToMessage(identity.WithPrincipal(t.Context(), identity.Principal{UserID: asker}), m).Answer.Steps[0]
	if own.Rule == nil || uuid.UUID(*own.Rule) != rule || own.To == nil || *own.To != "ann@example.com" || own.Ruled != nil {
		t.Errorf("the asker reads %+v", own)
	}
	for name, ctx := range map[string]any{"another member": identity.Principal{UserID: uuid.NewV7()}, "nobody": nil} {
		c := t.Context()
		if p, ok := ctx.(identity.Principal); ok {
			c = identity.WithPrincipal(c, p)
		}
		s := chathttp.ToMessage(c, m).Answer.Steps[0]
		if s.Rule != nil || s.To != nil || s.Ruled == nil || !*s.Ruled || s.Tool == nil {
			t.Errorf("%s reads %+v", name, s)
		}
	}
}
