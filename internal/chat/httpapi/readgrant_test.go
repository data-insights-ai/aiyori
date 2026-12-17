// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	chathttp "github.com/data-insights-ai/aiyori/internal/chat/httpapi"
)

// A reply of an agent asked where it is no member shows its call's grant
// to every reader, an outside agent's without an answer too; any other
// message shows none.
func TestAReplyShowsTheGrantOfItsCall(t *testing.T) {
	m := chat.MessageView{ReadGrant: chat.Grant{Reach: chat.ReachThread, Documents: true}}
	got := chathttp.ToMessage(t.Context(), m).ReadGrant
	if got == nil || *got != (api.ReplyGrant{Grant: api.InvocationGrantThread, Documents: true}) {
		t.Errorf("the reply's grant: %+v", got)
	}
	if got := chathttp.ToMessage(t.Context(), chat.MessageView{}).ReadGrant; got != nil {
		t.Errorf("another message's grant: %+v", got)
	}
}
