// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push_test

import (
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// The reactions to anna's message within one fold window go as one push,
// at its end, naming the latest reactor and no text, and only where she
// chose Activity and push.
func TestTheReactionsOfAFewMinutesGoAsOnePush(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, endpoint := h.pushPerson(o, "en")
	_, ben := h.Person()
	_, cleo := h.Person()
	o.Accounts[ben] = delivery.Actor{Name: "Ben Berger", Kind: identity.KindPerson}
	o.Accounts[cleo] = delivery.Actor{Name: "Cleo Chen", Kind: identity.KindPerson}
	c, message := h.Channel(anna, ben, cleo), uuid.NewV7()
	react := func(who uuid.UUID) {
		h.Now = h.Now.Add(30 * time.Second)
		h.Conversations.ReactionsTo[message] = append(h.Conversations.ReactionsTo[message], notify.Reaction{UserID: who, Emoji: "👍", At: h.Now})
		h.Deliver(notify.Request{
			ID: notify.ReactionRequestID(message, anna), ChannelID: c, MessageID: message, ActorID: who,
			Recipients: []notify.Recipient{{UserID: anna, Source: notify.SourceReaction}},
		})
		h.SendPushes()
	}

	react(ben)
	if later := o.Scheduled(); len(later) != 0 || len(o.Pushed()) != 0 {
		t.Fatalf("Activity only: scheduled %+v", later)
	}
	h.Update(ctx, preferences.SettingsChange{Level: notify.LevelMentions, TimeZone: "UTC", Reactions: new(notify.ReactionsPush)})
	react(cleo)
	react(ben)
	later := o.Scheduled()
	if len(later) != 2 || !later[0].At.Equal(later[1].At) || !later[0].At.Equal(h.Now.Truncate(delivery.ReactionFold).Add(delivery.ReactionFold)) {
		t.Fatalf("scheduled %+v, want both at the end of the window", later)
	}
	h.Now = later[0].At
	for _, job := range later {
		if err := h.service.Delayed(t.Context(), job.Payload); err != nil {
			t.Fatal(err)
		}
	}
	pushed := o.Pushed()
	if len(pushed) != 1 || pushed[0].Endpoint != endpoint || !strings.HasPrefix(pushed[0].Payload, `{"title":"Ben Berger","body":"Reacted to your message in`) {
		t.Errorf("pushed %+v, want one push naming Ben, the latest", pushed)
	}
}
