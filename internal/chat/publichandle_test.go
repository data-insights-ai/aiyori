// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// In a public channel a call that presents its invocation's read handle
// reads only within the grant, as anywhere: not the message before the
// one that asked, which the grant leaves out, nor the one after. The
// agent's own key without the handle reads the public channel as before.
func TestAHandleReadsOnlyItsGrantInAPublicChannel(t *testing.T) {
	s := chattest.NewStack(t)
	member, _ := s.Member()
	channel := s.Channel(member, "town-square", chat.KindPublic).ID
	before := s.Post(member, channel, "before")
	asked := s.Post(member, channel, "please look")
	after := s.Post(member, channel, "after")
	agent := uuid.NewV7()
	s.Accounts[agent] = true
	s.Invocations.Opened(chat.Invocation{
		ID: uuid.NewV7(), AgentID: agent, ChannelID: channel, MessageID: asked.ID, ReplyID: uuid.NewV7(),
		Grant: chat.Grant{Reach: chat.ReachMessage},
	})
	key := identity.Principal{UserID: agent, Role: identity.RoleMember, KeyID: uuid.NewV7()}
	withHandle := key
	withHandle.Invocation = "handle"
	handle := identity.WithPrincipal(t.Context(), withHandle)
	if _, err := s.Service.Message(handle, asked.ID); err != nil {
		t.Errorf("the asking message with the handle: %v", err)
	}
	for _, m := range []chat.MessageView{before, after} {
		if _, err := s.Service.Message(handle, m.ID); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("%q with the handle: %v", m.Markdown, err)
		}
	}
	own := identity.WithPrincipal(t.Context(), key)
	for _, m := range []chat.MessageView{before, asked, after} {
		if _, err := s.Service.Message(own, m.ID); err != nil {
			t.Errorf("%q with the key alone: %v", m.Markdown, err)
		}
	}
}
