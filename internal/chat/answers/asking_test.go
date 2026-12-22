// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A message tells its author which assistants it names but did not ask,
// and why, so a mention is never ignored without a word.
func TestAMessageTellsItsAuthorWhichAssistantsItDidNotAsk(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := a.Post(t, a.Ada, a.General, chattest.Mention(a.Other)+" and "+chattest.Mention(a.Bot)+" and "+chattest.Mention(a.BobID), uuid.UUID{})
	want := []chat.NotAsked{{AssistantID: a.Other, Reason: chat.NotAskedNotMember, Addable: true}}
	if !slices.Equal(m.NotAsked, want) {
		t.Errorf("public channel: %+v", m.NotAsked)
	}
	// A private channel's text reaches no outsider, but its author learns why.
	if m := a.Post(t, a.Ada, a.Design, chattest.Mention(a.Other)+" plans", uuid.UUID{}); !slices.Equal(m.NotAsked, want) {
		t.Errorf("private channel: %+v", m.NotAsked)
	}
	if m := a.Post(t, a.As(a.Bot), a.General, chattest.Mention(a.Other), uuid.UUID{}); len(m.NotAsked) != 0 {
		t.Errorf("an assistant's own message: %+v", m.NotAsked)
	}
}

// A disabled assistant is reported only to whoever manages it: its owner
// and admins. To everyone else it is as unknown as an id nobody has.
func TestADisabledAssistantIsReportedOnlyToWhoManagesIt(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Accounts.Owners[a.Bot] = a.AdaID
	a.Accounts.Accounts[a.Bot] = false
	a.Accounts.Accounts[a.Other] = false
	disabled := []chat.NotAsked{{AssistantID: a.Bot, Reason: chat.NotAskedDisabled}}
	if m := a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" "+chattest.Mention(a.Other), uuid.UUID{}); !slices.Equal(m.NotAsked, disabled) {
		t.Errorf("its owner: %+v", m.NotAsked)
	}
	m := a.Post(t, a.Bob, a.General, chattest.Mention(a.Bot)+" "+chattest.Mention(a.Other)+" "+chattest.Mention(uuid.NewV7()), uuid.UUID{})
	if len(m.NotAsked) != 0 {
		t.Errorf("a member who manages neither: %+v", m.NotAsked)
	}
	carla := uuid.NewV7()
	a.Accounts.Accounts[carla] = true
	if _, err := a.Channels.AddMember(a.Ada, a.General, carla); err != nil {
		t.Fatal(err)
	}
	admin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: carla, Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	if m := a.Post(t, admin, a.General, chattest.Mention(a.Bot), uuid.UUID{}); !slices.Equal(m.NotAsked, disabled) {
		t.Errorf("an admin: %+v", m.NotAsked)
	}
}

// Someone else's personal assistant that is not in the channel gets no
// entry, the same as an unknown id: its owner alone brings it in.
func TestSomeoneElsesAssistantIsNeverReported(t *testing.T) {
	a := assistants.NewAnswers(t)
	bobs := uuid.NewV7()
	a.Accounts.Accounts[bobs] = true
	a.Accounts.Assistants[bobs] = true
	a.Accounts.Owners[bobs] = a.BobID
	unknown := a.Post(t, a.Ada, a.General, chattest.Mention(uuid.NewV7()), uuid.UUID{})
	theirs := a.Post(t, a.Ada, a.General, chattest.Mention(bobs), uuid.UUID{})
	if len(theirs.NotAsked) != 0 || len(unknown.NotAsked) != 0 {
		t.Errorf("someone else's assistant %+v, an unknown id %+v", theirs.NotAsked, unknown.NotAsked)
	}
	if m := a.Post(t, a.Bob, a.General, chattest.Mention(bobs), uuid.UUID{}); len(m.NotAsked) != 1 || !m.NotAsked[0].Addable {
		t.Errorf("its owner: %+v", m.NotAsked)
	}
	_, notVisible := a.Writing.Ask(a.Ada, theirs.ID, bobs)
	_, notNamed := a.Writing.Ask(a.Ada, unknown.ID, bobs)
	if !errors.Is(notVisible, chat.ErrInvalidInput) || notVisible.Error() != notNamed.Error() {
		t.Errorf("asking tells them apart: %v / %v", notVisible, notNamed)
	}
}

// A direct conversation's members are fixed, so a mention there asks an
// assistant its author may bring in without it joining; it answers in
// the message's thread and reads the conversation only while that answer
// is open (chat.Access.Invocations).
func TestADirectConversationAsksAnAssistantThatIsNoMember(t *testing.T) {
	a := assistants.NewAnswers(t)
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	as := a.As(a.Other)
	if _, err := a.Service.Channel(as, direct.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("before it is asked the assistant reads the conversation: %v", err)
	}
	m := a.Post(t, a.Ada, direct.ID, chattest.Mention(a.Other), uuid.UUID{})
	if len(m.NotAsked) != 0 || len(m.Answers) != 1 {
		t.Fatalf("not asked %+v, answers %+v", m.NotAsked, m.Answers)
	}
	if _, err := a.Service.Channel(as, direct.ID); err != nil {
		t.Errorf("its answer open, the assistant reads the conversation: %v", err)
	}
	if err := a.Writing.WriteAnswer(as, m.Answers[0], "Done.", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Service.Channel(as, direct.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("its answer closed, the assistant still reads the conversation: %v", err)
	}
}

func TestAMessageOverTheLimitTellsWhichItDidNotAsk(t *testing.T) {
	a := assistants.NewAnswers(t)
	var text string
	var ids []uuid.UUID
	for range chat.MaxAssistantMentions + 1 {
		id := uuid.NewV7()
		a.Accounts.Accounts[id] = true
		a.Accounts.Assistants[id] = true
		if _, err := a.Channels.AddMember(a.Ada, a.General, id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		text += chattest.Mention(id) + " "
	}
	m := a.Post(t, a.Ada, a.General, text, uuid.UUID{})
	last := ids[len(ids)-1]
	if !slices.Equal(m.NotAsked, []chat.NotAsked{{AssistantID: last, Reason: chat.NotAskedLimit}}) {
		t.Errorf("over the limit: %+v", m.NotAsked)
	}
}

// After adding an assistant, the message's author asks it again; it
// answers in the message's thread as the mention would have.
func TestTheAuthorAsksAnAssistantAgainOnceItIsAMember(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := a.Post(t, a.Ada, a.General, "What does "+chattest.Mention(a.Other)+" think?", uuid.UUID{})
	if _, err := a.Writing.Ask(a.Ada, m.ID, a.Other); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("not yet a member: %v", err)
	}
	if _, err := a.Channels.AddMember(a.Ada, a.General, a.Other); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Writing.Ask(a.Bob, m.ID, a.Other); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("someone else asked: %v", err)
	}
	if _, err := a.Writing.Ask(a.Ada, m.ID, a.Bot); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an assistant the message does not name: %v", err)
	}
	reply, err := a.Writing.Ask(a.Ada, m.ID, a.Other)
	if err != nil {
		t.Fatal(err)
	}
	if reply.AuthorID != a.Other || reply.ThreadRootID != m.ID || reply.Answer.State != chat.AnswerQueued || reply.Answer.For != a.AdaID {
		t.Errorf("reply %+v", reply)
	}
	jobs := a.Store.Jobs()
	if len(jobs) != 1 || jobs[0].MessageID != m.ID || jobs[0].ReplyID != reply.ID || jobs[0].RequestedBy != a.AdaID {
		t.Errorf("jobs %+v", jobs)
	}
	// A message asks each assistant once: asking again, or for one the
	// post asked, is a conflict.
	if _, err := a.Writing.Ask(a.Ada, m.ID, a.Other); !errors.Is(err, chat.ErrAnsweredOnce) || !errors.Is(err, chat.ErrConflict) {
		t.Errorf("asked twice: %v", err)
	}
	asked := a.Post(t, a.Ada, a.General, chattest.Mention(a.Other)+" again", uuid.UUID{})
	if _, err := a.Writing.Ask(a.Ada, asked.ID, a.Other); !errors.Is(err, chat.ErrAnsweredOnce) {
		t.Errorf("asked one the post asked: %v", err)
	}
	if jobs := a.Store.Jobs(); len(jobs) != 1 {
		t.Errorf("a refused ask enqueued a job: %+v", jobs)
	}
}

// In a direct conversation of exactly one person and one assistant every
// message of the person asks it, mention or not, answered in the
// conversation itself; a conversation with more people asks by mention.
func TestADirectConversationWithAnAssistantAsksItWithEveryMessage(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Accounts.Owners[a.Bot] = a.AdaID
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.Bot})
	if err != nil {
		t.Fatal(err)
	}
	m := a.Post(t, a.Ada, direct.ID, "remember the milk", uuid.UUID{})
	jobs := a.Store.Jobs()
	if len(jobs) != 1 || jobs[0].Asked != chat.AskedByDirect || jobs[0].AssistantID != a.Bot ||
		jobs[0].ThreadRootID != (uuid.UUID{}) || jobs[0].MessageID != m.ID {
		t.Fatalf("jobs %+v", jobs)
	}
	reply, err := a.Service.Message(a.Ada, jobs[0].ReplyID)
	if err != nil || reply.ThreadRootID != (uuid.UUID{}) || reply.Answer.State != chat.AnswerQueued {
		t.Errorf("the answer is in the conversation: %+v, %v", reply, err)
	}
	// A reply in a thread there is answered in the thread.
	a.Post(t, a.Ada, direct.ID, "and eggs", m.ID)
	if jobs := a.Store.Jobs(); len(jobs) != 1 || jobs[0].Asked != chat.AskedByDirect || jobs[0].ThreadRootID != m.ID {
		t.Errorf("thread jobs %+v", jobs)
	}
	// Closing a direct answer tells the person as a direct message.
	a.Store.Notices()
	if err := a.Writing.WriteAnswer(a.As(a.Bot), jobs[0].ReplyID, "Noted.", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if got := a.Notices(t, jobs[0].ReplyID); !slices.Equal(got, []string{a.AdaID.String() + " direct"}) {
		t.Errorf("notices %v", got)
	}
	// The assistant's own messages ask nothing, and a group asks by mention.
	a.Post(t, a.As(a.Bot), direct.ID, "Noted.", uuid.UUID{})
	group, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.Bot, a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	a.Post(t, a.Ada, group.ID, "no one asked", uuid.UUID{})
	if jobs := a.Store.Jobs(); len(jobs) != 0 {
		t.Errorf("asked without a mention: %+v", jobs)
	}
}

// A direct conversation with a disabled assistant is read-only, as one
// with a disabled person; once it is enabled, a message there asks it
// without a mention again.
func TestADisabledDirectAssistantIsWrittenToOnceEnabled(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Accounts.Owners[a.Bot] = a.AdaID
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.Bot})
	if err != nil {
		t.Fatal(err)
	}
	a.Accounts.Accounts[a.Bot] = false
	if _, err := a.Messages.Post(a.Ada, direct.ID, chat.NewMessage{Markdown: "hello?"}); !errors.Is(err, chat.ErrDeactivated) || len(a.Store.Jobs()) != 0 {
		t.Errorf("disabled: %v", err)
	}
	a.Accounts.Accounts[a.Bot] = true
	a.Post(t, a.Ada, direct.ID, "hello again", uuid.UUID{})
	if jobs := a.Store.Jobs(); len(jobs) != 1 || jobs[0].Asked != chat.AskedByDirect {
		t.Errorf("asked again %+v", jobs)
	}
}

// A system line asks no assistant, nor does a message in a direct
// conversation that takes none.
func TestNoAskOnASystemLineOrInAReadOnlyConversation(t *testing.T) {
	a := assistants.NewAnswers(t)
	plans, err := a.Channels.CreateChannel(a.Bob, channels.NewChannel{Name: "plans", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Channels.Join(a.Ada, plans.ID); err != nil {
		t.Fatal(err)
	}
	page, err := a.History.Messages(a.Ada, plans.ID, uuid.UUID{}, 10)
	if err != nil || len(page.Items) == 0 || page.Items[0].System == nil {
		t.Fatalf("ada's line: %+v, %v", page.Items, err)
	}
	if _, err := a.Writing.Ask(a.Ada, page.Items[0].ID, a.Bot); !errors.Is(err, chat.ErrSystemMessage) {
		t.Errorf("asking on a line: %v", err)
	}
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	m := a.Post(t, a.Ada, direct.ID, "hi", uuid.UUID{})
	a.Accounts.Accounts[a.BobID] = false
	if _, err := a.Writing.Ask(a.Ada, m.ID, a.Bot); !errors.Is(err, chat.ErrDeactivated) {
		t.Errorf("asking in a direct conversation with a deactivated person: %v", err)
	}
}

// A removal that commits after the ask's checks, and before it writes,
// refuses it: who was taken out of the channel starts no run there.
func TestAMemberRemovedMeanwhileAsksNoAssistant(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := a.Post(t, a.Ada, a.General, "What does "+chattest.Mention(a.Other)+" think?", uuid.UUID{})
	if _, err := a.Channels.AddMember(a.Ada, a.General, a.Other); err != nil {
		t.Fatal(err)
	}
	a.Store.RemoveOnWrite(t, a.General, a.AdaID)
	if _, err := a.Writing.Ask(a.Ada, m.ID, a.Other); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("ada, removed, asks: %v, want ErrForbidden", err)
	}
	if jobs := a.Store.Jobs(); len(jobs) != 0 {
		t.Errorf("jobs %+v, want none", jobs)
	}
}
