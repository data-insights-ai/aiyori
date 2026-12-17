// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// porting is the module's chat port on an in-memory store, with the
// modules switched off that off names, in conversations without members.
func porting(caps invocations.Caps, off ...string) (invocations.Chat, *invocationstest.Store) {
	return portingIn(&world{}, caps, off...)
}

// world is what identity and integrations say of the agents and the
// people.
type world struct {
	people   invocationstest.People
	agents   invocationstest.Agents
	webhooks invocationstest.Webhooks
}

// portingIn is porting in w.
func portingIn(w *world, caps invocations.Caps, off ...string) (invocations.Chat, *invocationstest.Store) {
	store := invocationstest.NewStore()
	s := invocations.NewService(invocations.Ports{
		Store: store, Caps: caps, People: w.people, Agents: w.agents, Webhooks: w.webhooks,
	})
	return invocations.NewChat(s, func(name string) bool { return !slices.Contains(off, name) }), store
}

// asking is a member's mention of an assistant that is no member, in c,
// from a browser session that reads the conversation.
func asking(c chat.Channel) chat.Invoke {
	return chat.Invoke{
		AgentID: uuid.NewV7(), AgentKind: identity.KindAssistant, Channel: c,
		Message: chat.Message{ID: uuid.NewV7(), ChannelID: c.ID}, ReplyID: uuid.NewV7(),
		AskerID: uuid.NewV7(), AskerMember: true, Asked: chat.AskedByMention,
		AskerReads: chat.Grant{Reach: chat.ReachConversation, Documents: true},
	}
}

func channelOf(kind chat.Kind) chat.Channel {
	return chat.Channel{ID: uuid.NewV7(), Kind: kind, AssistantMode: chat.AssistantMention}
}

// A hosted assistant mentioned in a direct conversation of people answers
// as before, reading the conversation, whether or not its owner is in it;
// the call is logged without membership and chat reads it back.
func TestTheChatPortAdmitsAHostedAssistantInADirectConversation(t *testing.T) {
	port, store := porting(invocations.Caps{})
	in := asking(channelOf(chat.KindDirect))
	got, err := port.Invoke(t.Context(), in)
	if err != nil || !got.Admitted() || got.Invocation.Grant.Reach != chat.ReachConversation || got.Invocation.ReplyID != in.ReplyID {
		t.Fatalf("invoked %+v, %v", got, err)
	}
	logged := store.Invocations()
	if len(logged) != 1 || logged[0].Member || logged[0].Trigger != invocations.TriggerMention ||
		logged[0].Runtime != invocations.RuntimeHosted || logged[0].Hops != 1 {
		t.Errorf("logged %+v", logged)
	}
	open, err := port.Open(t.Context(), in.AgentID, in.Channel.ID)
	if err != nil || len(open) != 1 || open[0].MessageID != in.Message.ID {
		t.Fatalf("open %+v, %v", open, err)
	}
	err = port.Closed(t.Context(), in.ReplyID, chat.Answer{State: chat.AnswerDone})
	if err != nil {
		t.Fatal(err)
	}
	open, err = port.Open(t.Context(), in.AgentID, in.Channel.ID)
	if err != nil || len(open) != 0 || store.Invocations()[0].Outcome != invocations.OutcomeAnswered {
		t.Errorf("after its answer: open %+v, logged %+v, %v", open, store.Invocations(), err)
	}
}

// A hosted assistant that is no member of a channel answers there only
// behind the workspace's switch, with the conversation's switch not off,
// the channel's assistants on and the assistant module on, reading the
// thread; refused, it is not asked, or, for the module switched off, its
// reply closes as agentUnreachable.
func TestTheChatPortAdmitsAHostedAssistantInAChannelOnlyBehindTheSwitch(t *testing.T) {
	port, store := porting(invocations.Caps{})
	in := asking(channelOf(chat.KindPrivate))
	got, err := port.Invoke(t.Context(), in)
	if err != nil || !got.NotAsked {
		t.Errorf("the workspace's switch off: %+v, %v", got, err)
	}
	store.SetMentionWithoutMembership(true)
	got, err = port.Invoke(t.Context(), in)
	if err != nil || !got.Admitted() || got.Invocation.Grant.Reach != chat.ReachThread {
		t.Errorf("the switch on: %+v, %v", got, err)
	}
	off := in
	off.Channel.AssistantMode = chat.AssistantOff
	got, err = port.Invoke(t.Context(), off)
	if err != nil || !got.NotAsked {
		t.Errorf("assistants off in the channel: %+v, %v", got, err)
	}
	err = store.SwitchOff(t.Context(), invocations.Switch{ChannelID: in.Channel.ID, OffBy: uuid.NewV7(), OffAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	got, err = port.Invoke(t.Context(), in)
	if err != nil || !got.NotAsked {
		t.Errorf("the conversation's switch off: %+v, %v", got, err)
	}
	stopped, stoppedStore := porting(invocations.Caps{}, "assistant")
	stoppedStore.SetMentionWithoutMembership(true)
	got, err = stopped.Invoke(t.Context(), asking(channelOf(chat.KindPrivate)))
	if err != nil || got.Problem != chat.ProblemAgentUnreachable {
		t.Errorf("the assistant module off: %+v, %v", got, err)
	}
	if logged := stoppedStore.Invocations(); len(logged) != 1 || logged[0].Outcome != invocations.OutcomeAgentUnreachable {
		t.Errorf("the refusal logged %+v", logged)
	}
}

// A guest asks no agent that is no member, an encrypted conversation
// none at all, and an account of runtime none is no call.
func TestTheChatPortRefusesAGuestAnEncryptedConversationAndRuntimeNone(t *testing.T) {
	port, store := porting(invocations.Caps{})
	store.SetMentionWithoutMembership(true)
	guest := asking(channelOf(chat.KindDirect))
	guest.AskerGuest = true
	encrypted := asking(channelOf(chat.KindDirect))
	encrypted.Channel.Encrypted = true
	for name, in := range map[string]chat.Invoke{"guest": guest, "encrypted": encrypted} {
		got, err := port.Invoke(t.Context(), in)
		if err != nil || !got.NotAsked {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	bot := asking(channelOf(chat.KindPrivate))
	bot.AgentKind = identity.KindService
	before := len(store.Invocations())
	got, err := port.Invoke(t.Context(), bot)
	if err != nil || !got.NotAsked || len(store.Invocations()) != before {
		t.Errorf("runtime none: %+v, %v, logged %d", got, err, len(store.Invocations())-before)
	}
}

// A member is logged and answers as today, uncapped and read as a member,
// never by a grant; one hop past chat.MaxAgentDepth it is refused like
// any agent; past a cap an agent that is no member is rateLimited.
func TestTheChatPortLogsAMemberAndRefusesAChainTooDeep(t *testing.T) {
	port, store := porting(invocations.Caps{PerAsker: once{}, PerChannel: once{}})
	member := asking(channelOf(chat.KindPublic))
	member.Member = true
	for range 2 {
		got, err := port.Invoke(t.Context(), member)
		if err != nil || !got.Admitted() {
			t.Fatalf("a member: %+v, %v", got, err)
		}
		// A member's reply shows no "read: …" line: it reads as a member.
		if got.Invocation.Grant != (chat.Grant{}) {
			t.Errorf("a member's reply names the grant %+v", got.Invocation.Grant)
		}
	}
	if open, err := port.Open(t.Context(), member.AgentID, member.Channel.ID); err != nil || len(open) != 0 {
		t.Errorf("a member's call read by a grant: %+v, %v", open, err)
	}
	if logged := store.Invocations(); len(logged) != 2 || !logged[0].Member {
		t.Errorf("logged %+v", logged)
	}
	deep := member
	deep.Message.AgentDepth = chat.MaxAgentDepth
	got, err := port.Invoke(t.Context(), deep)
	if err != nil || got.Problem != chat.ProblemAgentUnreachable {
		t.Errorf("too deep: %+v, %v", got, err)
	}
	direct := asking(channelOf(chat.KindDirect))
	if got, err := port.Invoke(t.Context(), direct); err != nil || !got.Admitted() {
		t.Fatalf("the first: %+v, %v", got, err)
	}
	got, err = port.Invoke(t.Context(), direct)
	if err != nil || got.Problem != chat.ProblemRateLimited {
		t.Errorf("past the cap: %+v, %v", got, err)
	}
}

// An agent's message is as deep as its deepest open invocation there.
func TestTheChatPortTellsAnAgentsDepth(t *testing.T) {
	port, _ := porting(invocations.Caps{})
	in := asking(channelOf(chat.KindDirect))
	in.Message.AgentDepth = 1
	if _, err := port.Invoke(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	d, err := port.Depth(t.Context(), in.AgentID, identity.KindAssistant, in.Channel.ID)
	if err != nil || d != 2 {
		t.Errorf("the agent's depth %d, %v", d, err)
	}
	d, err = port.Depth(t.Context(), in.AskerID, identity.KindPerson, in.Channel.ID)
	if err != nil || d != 0 {
		t.Errorf("a person's depth %d, %v", d, err)
	}
}

// What the asker reads caps the grant: an asker who reads only the
// message (or, told nothing, only ids) gives no more, wherever the rule
// would give the conversation or the thread.
func TestTheChatPortNarrowsTheGrantToWhatTheAskerReads(t *testing.T) {
	port, store := porting(invocations.Caps{})
	store.SetMentionWithoutMembership(true)
	for _, kind := range []chat.Kind{chat.KindDirect, chat.KindPrivate} {
		in := asking(channelOf(kind))
		in.AskerReads = chat.Grant{Reach: chat.ReachMessage}
		got, err := port.Invoke(t.Context(), in)
		if err != nil || !got.Admitted() || got.Invocation.Grant.Reach != chat.ReachMessage {
			t.Errorf("%s, the asker reads the message: %+v, %v", kind, got, err)
		}
		in = asking(channelOf(kind))
		in.AskerReads = chat.Grant{}
		got, err = port.Invoke(t.Context(), in)
		if err != nil || got.Invocation.Grant.Reach != chat.ReachIDs {
			t.Errorf("%s, told nothing: %+v, %v", kind, got, err)
		}
	}
}
