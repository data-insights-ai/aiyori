// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// In a public channel everyone may be mentioned, but a guest only while it
// is a member: it reads no public channel besides (docs/explanation/guests.md).
func TestAPublicChannelMentionsAGuestOnlyAsAMember(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Person(identity.RoleAdmin)
	_, gusID := h.Person(identity.RoleGuest)
	_, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Store.Events()
	h.Post(ada, c.ID, "hi "+chattest.Mention(gusID)+" and "+chattest.Mention(bobID))
	if got := chattest.Topics(h.Store.Events()); slices.Contains(got, "mention.added "+chat.UserTopic(gusID)) ||
		!slices.Contains(got, "mention.added "+chat.UserTopic(bobID)) {
		t.Errorf("events %v: bob is told, the guest outside is not", got)
	}
	if _, err := h.Channels.AddMember(ada, c.ID, gusID); err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	h.Post(ada, c.ID, "now "+chattest.Mention(gusID))
	if got := chattest.Topics(h.Store.Events()); !slices.Contains(got, "mention.added "+chat.UserTopic(gusID)) {
		t.Errorf("events %v: the guest is a member now", got)
	}
}
