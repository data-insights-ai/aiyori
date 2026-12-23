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

// An agent that is no member reads a document only by a grant that takes in
// documents and reaches its message, and never the list of them.
func TestADocumentIsReadByItsGrant(t *testing.T) {
	for name, c := range map[string]struct {
		grant  chat.Grant
		before bool
		read   bool
	}{
		"before the asking message":      {chat.Grant{Reach: chat.ReachConversation, Documents: true}, true, true},
		"after the asking message":       {chat.Grant{Reach: chat.ReachConversation, Documents: true}, false, false},
		"a grant without documents":      {chat.Grant{Reach: chat.ReachConversation}, true, false},
		"a grant for the message asking": {chat.Grant{Reach: chat.ReachMessage, Documents: true}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := chattest.NewStack(t)
			member, _ := s.Member()
			channel := s.Channel(member, "plans", chat.KindPrivate).ID
			document := s.Post(member, channel, "Plan").ID
			asked := s.Post(member, channel, "please look").ID
			if !c.before {
				document = s.Post(member, channel, "Plan").ID
			}
			agent := uuid.NewV7()
			s.Accounts[agent] = true
			s.Invocations.Opened(chat.Invocation{
				ID: uuid.NewV7(), AgentID: agent, ChannelID: channel, MessageID: asked, ReplyID: uuid.NewV7(), Grant: c.grant,
			})
			ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: agent, Role: identity.RoleMember, SessionID: uuid.NewV7()})
			_, err := s.Service.DocumentChannel(ctx, document)
			if c.read != (err == nil) || err != nil && !errors.Is(err, chat.ErrNotFound) {
				t.Errorf("read: %v, want %v", err, c.read)
			}
			if _, err := s.Service.DocumentsChannel(ctx, channel); !errors.Is(err, chat.ErrNotFound) {
				t.Errorf("list: %v", err)
			}
			if _, err := s.Service.DocumentChannel(member, document); err != nil {
				t.Errorf("a member: %v", err)
			}
		})
	}
}
