// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Without the invocations module chat fails closed (docs/explanation/agents.md,
// "Ownership"): an assistant that is no member is not asked, not even in
// a direct conversation of people, and reads nothing there; a member
// answers as before.
func TestWithoutTheModuleNoAgentAnswersWhereItIsNoMember(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Service.SetInvocations(chat.NoInvocations{})
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	m := a.Post(t, a.Ada, direct.ID, chattest.Mention(a.Other), uuid.UUID{})
	if len(m.Answers) != 0 || len(m.NotAsked) != 1 || m.NotAsked[0].Reason != chat.NotAskedNotMember {
		t.Errorf("answers %+v, not asked %+v", m.Answers, m.NotAsked)
	}
	if jobs := a.Store.Jobs(); len(jobs) != 0 {
		t.Errorf("jobs %+v", jobs)
	}
	if _, err := a.Service.Message(a.As(a.Other), m.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the assistant reads the message: %v", err)
	}
	if _, err := a.Service.Channel(a.As(a.Other), direct.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the assistant reads the conversation: %v", err)
	}
	if _, err := a.Service.Members(a.As(a.Other), direct.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the assistant reads who is in it: %v", err)
	}
	member := a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot), uuid.UUID{})
	if len(member.Answers) != 1 || len(a.Store.Jobs()) != 1 {
		t.Errorf("a member's answer %+v", member.Answers)
	}
}

// A hosted assistant that is no member of a channel answers only where
// the port admits it (behind the workspace's switch, ADR 0040); until
// then the author hears it is no member, as before. Admitted, it reads
// its grant, the thread up to the message, and nothing else: not the
// channel, not another thread, not what came after.
func TestAnAssistantThatIsNoMemberReadsItsGrantOnly(t *testing.T) {
	a := assistants.NewAnswers(t)
	other := a.As(a.Other)
	elsewhere := a.Post(t, a.Ada, a.Design, "elsewhere", uuid.UUID{})
	root := a.Post(t, a.Ada, a.Design, "the plan", uuid.UUID{})
	off := a.Post(t, a.Ada, a.Design, chattest.Mention(a.Other), root.ID)
	if len(off.Answers) != 0 || len(off.NotAsked) != 1 || off.NotAsked[0].Reason != chat.NotAskedNotMember {
		t.Fatalf("switched off: answers %+v, not asked %+v", off.Answers, off.NotAsked)
	}
	a.Invocations.Channels = true
	asked := a.Post(t, a.Ada, a.Design, chattest.Mention(a.Other)+" summarize", root.ID)
	if len(asked.Answers) != 1 || len(asked.NotAsked) != 0 {
		t.Fatalf("switched on: answers %+v, not asked %+v", asked.Answers, asked.NotAsked)
	}
	later := a.Post(t, a.Ada, a.Design, "after the ask", root.ID)
	for _, m := range []chat.MessageView{root, off, asked} {
		if _, err := a.Service.Message(other, m.ID); err != nil {
			t.Errorf("its thread up to the ask: %v", err)
		}
	}
	for _, m := range []chat.MessageView{elsewhere, later} {
		if _, err := a.Service.Message(other, m.ID); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("outside its grant: %v", err)
		}
	}
	if _, err := a.Service.Kernel().AccessTo(other, a.Design); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a thread grant reads the channel as a member: %v", err)
	}
	if _, err := a.Service.Channel(other, a.Design); err != nil {
		t.Errorf("the channel it answers in: %v", err)
	}
	replies, err := a.History.Replies(other, root.ID, uuid.UUID{}, 50)
	if err != nil || len(replies.Items) != 3 {
		t.Errorf("the thread's replies it reads: %d (want its own answer, the two asks), %v", len(replies.Items), err)
	}
	listed, err := a.History.Messages(other, a.Design, uuid.UUID{}, 50)
	if err != nil || len(listed.Items) != 1 || listed.Items[0].ID != root.ID {
		t.Errorf("the channel's list holds only the thread's root: %+v, %v", listed.Items, err)
	}
}

// An agent that is no member writes only its invocation's reply, never
// another message, and nothing once the reply closed.
func TestAnAgentThatIsNoMemberWritesOnlyItsReply(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Invocations.Channels = true
	other := a.As(a.Other)
	asked := a.Post(t, a.Ada, a.Design, chattest.Mention(a.Other), uuid.UUID{})
	bots := a.Post(t, a.Ada, a.Design, chattest.Mention(a.Bot), uuid.UUID{})
	k := a.Service.Kernel()
	if err := k.MayWrite(other, asked.Answers[0]); err != nil {
		t.Errorf("its reply: %v", err)
	}
	if err := k.MayWrite(other, bots.Answers[0]); err == nil {
		t.Error("it writes another agent's reply")
	}
	if err := k.MayWrite(other, asked.ID); err == nil {
		t.Error("it writes the message it reads")
	}
	if _, err := a.Messages.Post(other, a.Design, chat.NewMessage{Markdown: "hello"}); err == nil {
		t.Error("it posts in the channel")
	}
	if err := a.Writing.WriteAnswer(other, asked.Answers[0], "Done.", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if got := a.Invocations.Ended[asked.Answers[0]]; got.State != chat.AnswerDone {
		t.Errorf("the invocation closed with %+v", got)
	}
	if err := k.MayWrite(other, asked.Answers[0]); err == nil {
		t.Error("it writes after its reply closed")
	}
	if _, err := a.Service.Message(other, asked.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("it reads after its reply closed: %v", err)
	}
}

// An external agent asked without membership gets no answer chat opens:
// no row the previous release reads as an open answer (AnswersIn: an
// open answer by the agent in the channel), so a rollback widens no
// access (docs/explanation/agents.md, "Rollback"). It reads only its grant.
func TestAnExternalInvocationOpensNoAnswer(t *testing.T) {
	a := assistants.NewAnswers(t)
	agent := uuid.NewV7()
	a.Accounts.Accounts[agent], a.Accounts.Services[agent] = true, true
	a.Invocations.External = &chat.Grant{Reach: chat.ReachMessage}
	before := a.Post(t, a.Ada, a.Design, "before", uuid.UUID{})
	m := a.Post(t, a.Ada, a.Design, chattest.Mention(agent)+" look", uuid.UUID{})
	if len(m.Answers) != 0 || len(a.Store.Jobs()) != 0 {
		t.Errorf("answers %+v", m.Answers)
	}
	if n := len(a.Invocations.Calls); n != 1 || a.Invocations.Calls[0].AgentKind != identity.KindService || a.Invocations.Calls[0].Member {
		t.Fatalf("calls %+v", a.Invocations.Calls)
	}
	// The port decides on the members the message was posted among.
	members, err := a.Service.MemberIDs(t.Context(), a.Design)
	if err != nil || len(members) == 0 || !slices.Equal(a.Invocations.Calls[0].Members, members) {
		t.Errorf("members told %v, want %v (%v)", a.Invocations.Calls[0].Members, members, err)
	}
	page, err := a.History.Messages(a.Ada, a.Design, uuid.UUID{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := a.History.Replies(a.Ada, m.ID, uuid.UUID{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range append(page.Items, thread.Items...) {
		if v.AuthorID == agent && v.Answer.Open() {
			t.Errorf("an open answer by the external agent: %+v", v.Message)
		}
	}
	as := a.As(agent)
	if _, err := a.Service.Message(as, m.ID); err != nil {
		t.Errorf("its message: %v", err)
	}
	if _, err := a.Service.Message(as, before.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a message beyond its grant: %v", err)
	}
}

// A refused invocation never refuses the message: it posts, and the
// answer closes at once with the problem the asker sees; no job runs.
func TestARefusedInvocationStillPosts(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Invocations.Refuse = chat.ProblemAgentUnreachable
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	m := a.Post(t, a.Ada, direct.ID, chattest.Mention(a.Other)+" help", uuid.UUID{})
	if len(m.Answers) != 1 || len(a.Store.Jobs()) != 0 {
		t.Fatalf("answers %+v", m.Answers)
	}
	reply, err := a.Service.Message(a.Ada, m.Answers[0])
	if err != nil || reply.Answer.State != chat.AnswerFailed || reply.Answer.Problem != chat.ProblemAgentUnreachable || reply.Answer.ClosedAt.IsZero() {
		t.Errorf("the reply %+v, %v", reply.Answer, err)
	}
	if _, err := a.Service.Message(a.As(a.Other), m.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the refused agent reads: %v", err)
	}
}

// A guest asks no agent that is no member (docs/explanation/guests.md): the check refuses
// it, and the guest hears no more than that it is no member.
func TestAGuestAsksNoAgentThatIsNoMember(t *testing.T) {
	a := assistants.NewAnswers(t)
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	guest := identity.WithPrincipal(context.Background(), identity.Principal{UserID: a.BobID, Role: identity.RoleGuest})
	m := a.Post(t, guest, direct.ID, chattest.Mention(a.Other), uuid.UUID{})
	if len(m.Answers) != 0 || len(a.Store.Jobs()) != 0 {
		t.Errorf("a guest's mention opened %+v", m.Answers)
	}
	if len(a.Invocations.Calls) != 1 || !a.Invocations.Calls[0].AskerGuest {
		t.Errorf("the port was not told the asker is a guest: %+v", a.Invocations.Calls)
	}
}

// A message an agent posts has a depth of at least 1 (docs/explanation/agents.md, "Hops
// and loops"), whatever its client declared, so its answers run one hop
// further down the chain; a person's keeps what it declared.
func TestAnAgentsMessageIsAtLeastOneDeep(t *testing.T) {
	a := assistants.NewAnswers(t)
	agent := uuid.NewV7()
	a.Accounts.Accounts[agent], a.Accounts.Services[agent] = true, true
	if _, err := a.Channels.AddMember(a.Ada, a.General, agent); err != nil {
		t.Fatal(err)
	}
	m, err := a.Messages.Post(a.As(agent), a.General, chat.NewMessage{Markdown: chattest.Mention(a.Bot) + " book it"})
	if err != nil {
		t.Fatal(err)
	}
	if jobs := a.Store.Jobs(); m.AgentDepth != 1 || len(jobs) != 1 || jobs[0].AgentDepth != 1 {
		t.Errorf("depth %d, jobs %+v", m.AgentDepth, jobs)
	}
	person := a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" again", uuid.UUID{})
	if person.AgentDepth != 0 {
		t.Errorf("a person's message is %d deep", person.AgentDepth)
	}
}

// A wake no person is behind (an event rule's) is asked by no member:
// an assistant that is no member reads nothing by it, not even in a
// direct conversation of people, where a person's mention would let it.
func TestAWakeWithNoPersonAdmitsNoAgentThatIsNoMember(t *testing.T) {
	a := assistants.NewAnswers(t)
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	m := a.Post(t, a.Ada, direct.ID, "the plan", uuid.UUID{})
	err = a.Wakes.WakeAssistant(t.Context(), wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: a.Other, ChannelID: direct.ID, ThreadRootID: m.ID, MessageID: m.ID,
		Asked: chat.AskedByEventRule, Wake: wakes.Wake{Kind: wakes.WakeEventRule, ItemID: uuid.NewV7(), Instruction: "Summarize."},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := a.Invocations.Calls
	if len(calls) != 1 || calls[0].AskerMember || calls[0].AskerReads.Reach != "" {
		t.Errorf("the port was told %+v", calls)
	}
	if _, err := a.Service.Message(a.As(a.Other), m.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the woken assistant reads the conversation: %v", err)
	}
}

// What the asker reads caps the grant: one who asks with an API key that
// may not read chat reads nothing but ids, and the port is told so; a
// browser session reads the conversation it is a member of.
func TestTheAskersReadsAreToldToThePort(t *testing.T) {
	a := assistants.NewAnswers(t)
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	a.Post(t, a.Ada, direct.ID, chattest.Mention(a.Other), uuid.UUID{})
	keyed := identity.WithPrincipal(context.Background(), identity.Principal{
		UserID: a.AdaID, Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeChatWrite},
	})
	a.Post(t, keyed, direct.ID, chattest.Mention(a.Other)+" again", uuid.UUID{})
	calls := a.Invocations.Calls
	if len(calls) != 2 || calls[0].AskerReads.Reach != chat.ReachConversation || calls[1].AskerReads.Reach != chat.ReachIDs {
		t.Errorf("the asker's reads told %+v", calls)
	}
}

// A follow-up in a channel wakes for the person who set it: as a member
// they read the conversation, but one asked with an API key reads ids
// alone, since the key's scopes are not at hand to say more (no assistant
// that is no member answered in a channel before invocations).
func TestAFollowUpReadsWhatItsPersonReads(t *testing.T) {
	a := assistants.NewAnswers(t)
	for _, key := range []uuid.UUID{{}, uuid.NewV7()} {
		err := a.Wakes.WakeAssistant(t.Context(), wake.Request{
			ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, KeyID: key, ChannelID: a.Design, Asked: chat.AskedByMention,
			Wake: wakes.Wake{Kind: wakes.WakeFollowUp, ItemID: uuid.NewV7(), Instruction: "Look again."},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	calls := a.Invocations.Calls
	if len(calls) != 2 || !calls[0].AskerMember || calls[0].AskerReads.Reach != chat.ReachConversation || calls[1].AskerReads.Reach != chat.ReachIDs {
		t.Errorf("the port was told %+v", calls)
	}
}

// An ids grant knows the ids it was sent and no more: not the channel,
// not its members, not a message; a message grant knows the channel it
// answers in.
func TestAnIDsGrantReadsNoChannel(t *testing.T) {
	a := assistants.NewAnswers(t)
	agent := uuid.NewV7()
	a.Accounts.Accounts[agent], a.Accounts.Services[agent] = true, true
	a.Invocations.External = &chat.Grant{Reach: chat.ReachIDs}
	m := a.Post(t, a.Ada, a.Design, chattest.Mention(agent)+" look", uuid.UUID{})
	as := a.As(agent)
	if _, err := a.Service.Channel(as, a.Design); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the channel: %v", err)
	}
	if _, err := a.Service.Members(as, a.Design); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("its members: %v", err)
	}
	if _, err := a.Service.Message(as, m.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the message: %v", err)
	}
	a.Invocations.External = &chat.Grant{Reach: chat.ReachMessage}
	a.Post(t, a.Ada, a.Design, chattest.Mention(agent)+" now", uuid.UUID{})
	if _, err := a.Service.Channel(as, a.Design); err != nil {
		t.Errorf("a message grant's channel: %v", err)
	}
}

// A wake for a guest (a follow-up they set) tells the port the asker is
// a guest, so an assistant that is no member never answers it, as a
// guest's mention never asks one (docs/explanation/guests.md).
func TestAWakeForAGuestTellsThePortSo(t *testing.T) {
	a := assistants.NewAnswers(t)
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	a.Accounts.GuestIDs[a.BobID] = true
	err = a.Wakes.WakeAssistant(t.Context(), wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.BobID, ChannelID: direct.ID, Asked: chat.AskedByMention,
		Wake: wakes.Wake{Kind: wakes.WakeFollowUp, ItemID: uuid.NewV7(), Instruction: "Look again."},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := a.Invocations.Calls
	if len(calls) != 1 || !calls[0].AskerGuest || !calls[0].AskerMember {
		t.Errorf("the port was told %+v", calls)
	}
}

// A refused external agent is refused as a hosted one is: the message
// posts, and its reply closes at once with agentUnreachable, which the
// asker sees; the reply is closed, so it is no open answer of the agent.
func TestARefusedExternalInvocationStillPosts(t *testing.T) {
	a := assistants.NewAnswers(t)
	agent := uuid.NewV7()
	a.Accounts.Accounts[agent], a.Accounts.Services[agent] = true, true
	a.Invocations.Refuse = chat.ProblemAgentUnreachable
	m := a.Post(t, a.Ada, a.Design, chattest.Mention(agent)+" look", uuid.UUID{})
	if len(m.Answers) != 1 || len(a.Store.Jobs()) != 0 {
		t.Fatalf("answers %+v", m.Answers)
	}
	reply, err := a.Service.Message(a.Ada, m.Answers[0])
	if err != nil || reply.AuthorID != agent || reply.Answer.Open() || reply.Answer.Problem != chat.ProblemAgentUnreachable {
		t.Errorf("the reply %+v, %v", reply.Message, err)
	}
}

// A follow-up of a hosted assistant that is no member of a direct
// conversation of people reads that conversation up to its wake, as
// before invocations (ADR 0040: hosted direct conversations stay as they
// are), set in a browser session or with an API key that may read chat;
// documents only with channel-documents:read too. A key that may not read chat
// never read it, and gives ids alone.
func TestAFollowUpInADirectConversationReadsWhatItsPersonReads(t *testing.T) {
	key := uuid.NewV7()
	keyed := func(scopes ...string) identity.Principal {
		return identity.Principal{UserID: uuid.UUID{}, Role: identity.RoleMember, KeyID: key, Scopes: scopes}
	}
	limited := keyed(identity.ScopeChatRead, identity.ScopeChannelDocumentsRead)
	limited.Channels = []uuid.UUID{uuid.NewV7()}
	all := chat.Grant{Reach: chat.ReachConversation, Documents: true}
	conversation, ids := chat.Grant{Reach: chat.ReachConversation}, chat.Grant{Reach: chat.ReachIDs}
	for name, c := range map[string]struct {
		key    uuid.UUID
		person identity.Principal
		want   chat.Grant
	}{
		"a browser session":        {want: all},
		"a key that reads all":     {key: key, person: keyed(identity.ScopeChatRead, identity.ScopeChannelDocumentsRead), want: all},
		"a key without documents":  {key: key, person: keyed(identity.ScopeChatRead), want: conversation},
		"a key that may not read":  {key: key, person: keyed(identity.ScopeChatWrite, identity.ScopeChannelDocumentsRead), want: ids},
		"a key nobody rebuilt":     {key: key, want: ids},
		"a key for other channels": {key: key, person: limited, want: ids},
	} {
		a := assistants.NewAnswers(t)
		direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
		if err != nil {
			t.Fatal(err)
		}
		m := a.Post(t, a.Ada, direct.ID, "the plan", uuid.UUID{})
		person := c.person
		if c.person.KeyID != (uuid.UUID{}) {
			person.UserID = a.AdaID
		}
		err = a.Wakes.WakeAssistant(t.Context(), wake.Request{
			ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, KeyID: c.key, Person: person, ChannelID: direct.ID, Asked: chat.AskedByMention,
			Wake: wakes.Wake{Kind: wakes.WakeFollowUp, ItemID: uuid.NewV7(), Instruction: "Look again."},
		})
		if err != nil {
			t.Fatal(err)
		}
		if calls := a.Invocations.Calls; len(calls) != 1 || calls[0].AskerReads != c.want {
			t.Errorf("%s: the port was told %+v, want %+v", name, calls[len(calls)-1].AskerReads, c.want)
		}
		_, err = a.Service.Message(a.As(a.Other), m.ID)
		if reads := c.want.Reach == chat.ReachConversation; (err == nil) != reads {
			t.Errorf("%s: the follow-up reads the conversation: %v, want %v", name, err, reads)
		}
	}
}
