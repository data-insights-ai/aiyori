// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A workflow's step asks an agent that runs outside once with its message,
// for the step's asker and until its deadline, and not as a mention of the
// account that posts too.
func TestAStepsMessageAsksItsAgentForTheAsker(t *testing.T) {
	a := assistants.NewAnswers(t)
	agent := uuid.NewV7()
	a.Accounts.Accounts[agent], a.Accounts.Services[agent] = true, true
	a.Invocations.External = &chat.Grant{Reach: chat.ReachMessage}
	if _, err := a.Channels.AddMember(a.Ada, a.Design, a.BobID); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(24 * time.Hour)
	bob := identity.Principal{UserID: a.BobID, Role: identity.RoleMember}
	in := chat.NewMessage{Markdown: chattest.Mention(agent) + " look", Asks: &chat.AgentAsk{AgentID: agent, Asker: bob, Until: until}}
	m, err := a.Messages.Post(a.Ada, a.Design, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Invocations.Calls) != 1 || len(m.Answers) != 0 {
		t.Fatalf("calls %+v, answers %v; want the one call and no answer", a.Invocations.Calls, m.Answers)
	}
	c := a.Invocations.Calls[0]
	if c.AgentID != agent || c.AskerID != a.BobID || c.Asked != chat.AskedByWorkflow || !c.Until.Equal(until) || c.Message.ID != m.ID {
		t.Errorf("asked %+v", c)
	}
}

// Where the agent may not be asked nothing is posted.
func TestAStepsMessageIsNotPostedWhereItsAgentIsNotAsked(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Service.SetInvocations(chat.NoInvocations{})
	agent, id := uuid.NewV7(), uuid.NewV7()
	a.Accounts.Accounts[agent], a.Accounts.Services[agent] = true, true
	in := chat.NewMessage{
		ID: id, Markdown: chattest.Mention(agent) + " look",
		Asks: &chat.AgentAsk{AgentID: agent, Asker: identity.Principal{UserID: a.BobID}, Until: time.Now().Add(time.Hour)},
	}
	_, err := a.Messages.Post(a.Ada, a.Design, in)
	if !errors.Is(err, chat.ErrAgentNotAsked) || !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("posted: %v; want ErrAgentNotAsked", err)
	}
	if _, err := a.Service.Message(a.Ada, id); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the message stands: %v", err)
	}
}

// A step's agent is asked before the others its message mentions: the port
// takes the steps' lock first (Open).
func TestAStepsAgentIsAskedFirst(t *testing.T) {
	a := assistants.NewAnswers(t)
	asked, other := uuid.NewV7(), uuid.NewV7()
	for _, id := range []uuid.UUID{asked, other} {
		a.Accounts.Accounts[id], a.Accounts.Services[id] = true, true
	}
	a.Invocations.External = &chat.Grant{Reach: chat.ReachMessage}
	ada := identity.Principal{UserID: a.AdaID, Role: identity.RoleMember}
	_, err := a.Messages.Post(a.Ada, a.Design, chat.NewMessage{
		Markdown: chattest.Mention(a.Bot) + chattest.Mention(other) + chattest.Mention(asked) + " look",
		Asks:     &chat.AgentAsk{AgentID: asked, Asker: ada, Until: time.Now().Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls := a.Invocations.Calls; len(calls) != 3 || calls[0].AgentID != asked {
		t.Errorf("asked %+v; want the step's agent first of three", calls)
	}
}
