// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"testing"
	"uuid"

	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/fanout"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

func TestTheModulesWriteTheSameUserTopics(t *testing.T) {
	t.Parallel()
	id := uuid.NewV7()
	if notify.UserTopic(id) != chat.UserTopic(id) || identity.UserTopic(id) != chat.UserTopic(id) {
		t.Errorf("user topics differ: %q, %q, %q", notify.UserTopic(id), chat.UserTopic(id), identity.UserTopic(id))
	}
}

func TestTheOutboxRoutesNotificationRequestsToNotify(t *testing.T) {
	t.Parallel()
	store := notifytest.NewStore()
	talk := notifytest.NewConversations()
	notifications := notify.NewService(store, talk)
	node := quietNode{}
	routes := outboxRoutes(realtime.Publisher{Node: node}, fanout.New(notifications, store))
	ada := uuid.NewV7()
	r := notify.NewRequest()
	r.ChannelID, r.MessageID, r.ActorID = uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	talk.MembersOf[r.ChannelID] = []uuid.UUID{ada}
	r.Recipients = []notify.Recipient{{UserID: ada, Source: notify.SourceMention}}
	payload, _ := r.Payload()
	if err := routes.Publish(t.Context(), rhooutbox.Entry{Topic: outbox.Notify, RoutingKey: outbox.Notify, MessageType: r.Type(), Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if got := store.All(); len(got) != 1 || got[0].RecipientID != ada {
		t.Errorf("stored %+v, want ada's notification", got)
	}
	if err := routes.Publish(t.Context(), rhooutbox.Entry{Topic: "elsewhere", RoutingKey: "x", Payload: payload}); err == nil {
		t.Error("an unknown topic was published")
	}
}

// quietNode is a Centrifuge node that publishes nowhere.
type quietNode struct{}

func (quietNode) Publish(string, []byte) error     { return nil }
func (quietNode) PublishLive(string, []byte) error { return nil }
func (quietNode) PublishMany(context.Context, []string, []byte) ([]string, error) {
	return nil, nil
}
func (quietNode) Unsubscribe(string, string) error { return nil }
func (quietNode) Resubscribe(string) error         { return nil }
