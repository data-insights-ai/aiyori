// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// An assistant asked in a direct conversation of people that it is no
// member of searches the workspace for them and cites what they read, as
// before invocations: its grant reads the conversation. It finds and
// cites nothing of the conversation posted after the message that asked.
func TestAnAssistantAskedInADirectConversationSearchesForItsPeople(t *testing.T) {
	h, _ := searchHarness(t)
	ada, _ := h.Member()
	_, bobID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	direct, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	public := h.Post(ada, general.ID, "release notes are ready")
	before := h.Post(ada, direct.ID, "the launch plan draft")
	asked := h.Post(ada, direct.ID, "please summarize")
	after := h.Post(ada, direct.ID, "the launch moved to May")
	h.embedAll()
	assistant := uuid.NewV7()
	h.Accounts[assistant] = true
	h.Invocations.Opened(chat.Invocation{
		ID: uuid.NewV7(), AgentID: assistant, ChannelID: direct.ID, MessageID: asked.ID, ReplyID: uuid.NewV7(),
		Grant: chat.Grant{Reach: chat.ReachConversation},
	})
	run := identity.WithPrincipal(t.Context(), identity.Principal{UserID: assistant, Role: identity.RoleMember})

	got := h.ask(run, "launch", direct.ID)
	if !slices.Contains(got, public.ID) || !slices.Contains(got, before.ID) || slices.Contains(got, after.ID) {
		t.Errorf("found %v: want %v and %v, never %v", got, public.ID, before.ID, after.ID)
	}
	cited, err := h.service.Citable(run, direct.ID, []uuid.UUID{public.ID, before.ID, after.ID})
	if err != nil || len(cited) != 2 || !slices.Contains(cited, public.ID) || !slices.Contains(cited, before.ID) {
		t.Errorf("citable %v, %v: want %v and %v", cited, err, public.ID, before.ID)
	}
}
