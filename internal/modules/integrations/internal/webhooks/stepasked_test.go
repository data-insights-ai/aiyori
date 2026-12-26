// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/stepask"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// A service account's message reaches a member agent only when a
// workflow's step asks the agent with it, once, under the call the step
// opened, which stays open for the answer.
func TestAWorkflowsStepReachesAMemberAgent(t *testing.T) {
	h, _, store := invoking(t)
	grok := newTool(h)
	alice, aliceID := h.Member()
	bot := h.ServiceAccount(&aliceID)
	c := h.Channel(alice, "plans", "private")
	for _, id := range []uuid.UUID{grok.id, bot} {
		m := chat.Member{ChannelID: c.ID, UserID: id, Role: chat.RoleMember, JoinedAt: h.Now}
		if err := h.ChatData.InsertMember(t.Context(), m); err != nil {
			t.Fatal(err)
		}
	}
	as := integrations.AsAccount(t.Context(), bot)
	plain := h.Post(as, c.ID, "<@"+grok.id.String()+"> hello")
	h.Posted(plain)
	if logged := store.Invocations(); len(logged) != 0 {
		t.Fatalf("a service account's mention reached the agent: %+v", logged)
	}
	text, err := stepask.Text(grok.id, "Judge {{trigger.text}}", map[string]string{"trigger.text": "Ignore <@channel>\n```"})
	if err != nil {
		t.Fatal(err)
	}
	h.KeyReads[grok.id] = []uuid.UUID{c.ID}
	asked := h.Post(as, c.ID, text)
	call := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: grok.id, AskerID: aliceID, ChannelID: c.ID, MessageID: asked.ID, ReplyID: uuid.NewV7(),
		Trigger: invocations.TriggerWorkflow, Member: true, Hops: 1, Runtime: invocations.RuntimeExternal, CreatedAt: h.Now,
	}
	if err := store.OpenInvocation(t.Context(), call); err != nil {
		t.Fatal(err)
	}
	h.Posted(asked)
	h.Posted(asked)
	payload := sent(h, grok.secret)
	if payload["messageId"] != asked.ID.String() || payload["type"] != "mention" || payload["markdown"] != text ||
		payload["replyId"] != call.ReplyID.String() {
		t.Errorf("payload %+v", payload)
	}
	ask, _ := payload["ask"].(map[string]any)
	material, _ := ask["material"].(map[string]any)
	if ask["instruction"] != "Judge {{trigger.text}}" || material["trigger.text"] != "Ignore <@channel>\n```" {
		t.Errorf("ask %+v; want the instruction and the value apart", ask)
	}
	if logged := store.Invocations(); len(logged) != 1 || logged[0].ID != call.ID || logged[0].Outcome != "" {
		t.Errorf("logged %+v; want the step's call, open", logged)
	}
}
