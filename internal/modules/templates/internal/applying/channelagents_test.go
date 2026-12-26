// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
)

// The templates whose agent answers what happens in a channel: Support
// triage and Onboarding buddy.

// person is a new person of the workspace.
func (w *engineWorld) person() uuid.UUID {
	id := uuid.NewV7()
	w.engine.People.Add(id, identity.KindPerson, false)
	return id
}

// Each request is answered in its own thread, by what the applier wrote
// about who takes it and about action items; a reply there starts nothing,
// nor does a message to an agent, hosted or external.
func TestARequestIsTriagedInItsThread(t *testing.T) {
	w := newEngineWorld(t)
	const who, actionItems = "Invoices: Ann. Faults: Bo.", "Only for faults."
	a := w.apply(applying.Request{TemplateID: "support-triage", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channel": w.channel.String(), "who": who, "actionItems": actionItems,
	}})
	member := w.person()
	w.engine.Chat.Join(w.channel, member, chat.RoleMember)
	request, err := w.engine.Say(t.Context(), w.channel, member, uuid.UUID{}, "The shop is down")
	if err != nil {
		t.Fatal(err)
	}
	asked := w.engine.Chat.Wakes()
	if len(asked) != 1 || asked[0].AssistantID != a.Parts[0].ID || asked[0].ChannelID != w.channel || asked[0].ThreadRootID != request {
		t.Fatalf("asked %+v; want the agent, in the request's thread", asked)
	}
	if told := asked[0].Wake.Instruction; !strings.Contains(told, who) || !strings.Contains(told, actionItems) {
		t.Errorf("told %q", told)
	}
	if said := asked[0].Wake.Messages["trigger.text"]; said != request {
		t.Errorf("read %+v; want the request", asked[0].Wake.Messages)
	}
	if _, err := w.engine.Say(t.Context(), w.channel, member, request, "It is back"); err != nil {
		t.Fatal(err)
	}
	external := uuid.NewV7()
	w.engine.People.Add(external, identity.KindService, false)
	for _, agent := range []uuid.UUID{a.Parts[0].ID, external} {
		if _, err := w.engine.Say(t.Context(), w.channel, member, uuid.UUID{}, "<@"+agent.String()+"> my invoice is wrong"); err != nil {
			t.Fatal(err)
		}
	}
	if asked := w.engine.Chat.Wakes(); len(asked) != 1 {
		t.Errorf("asked %d times, also at a reply or a mention", len(asked))
	}
}

// Who joins is welcomed once, also when they leave and join again, and the
// channel's document has its purpose.
func TestWhoJoinsIsWelcomedOnce(t *testing.T) {
	w := newEngineWorld(t)
	const purpose = "Here the team plans its work."
	a := w.apply(applying.Request{TemplateID: "onboarding-buddy", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channel": w.channel.String(), "purpose": purpose,
	}})
	if w.docs.section != purpose {
		t.Errorf("the document's purpose is %q", w.docs.section)
	}
	joined := w.person()
	for range 2 {
		if err := w.engine.Joined(t.Context(), w.channel, joined); err != nil {
			t.Fatal(err)
		}
	}
	asked := w.engine.Chat.Wakes()
	if len(asked) != 1 || asked[0].AssistantID != a.Parts[0].ID || asked[0].ChannelID != w.channel {
		t.Fatalf("asked %+v; want one welcome", asked)
	}
	if got := asked[0].Wake.Material["trigger.member"]; got != joined.String() {
		t.Errorf("told %+v; want who joined", asked[0].Wake.Material)
	}
}
