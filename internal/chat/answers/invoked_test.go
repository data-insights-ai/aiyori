// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
)

// An external agent that is no member answers by posting its reply under
// the reply's id: text only, in the thread of the message that asked,
// which closes the invocation; any other message of it, a second answer
// and one with a file are refused, and a member's post is unchanged.
func TestAnExternalAgentAnswersIntoItsReplyOnly(t *testing.T) {
	a := assistants.NewAnswers(t)
	agent := uuid.NewV7()
	a.Accounts.Accounts[agent], a.Accounts.Services[agent] = true, true
	a.Invocations.External = &chat.Grant{Reach: chat.ReachMessage}
	m := a.Post(t, a.Ada, a.Design, chattest.Mention(agent)+" look", uuid.UUID{})
	reply := a.Invocations.Calls[0].ReplyID
	as := a.As(agent)
	_, err := a.Messages.Post(as, a.Design, chat.NewMessage{ID: uuid.NewV7(), Markdown: "elsewhere"})
	if !errors.Is(err, chat.ErrNotFound) && !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a message beside its reply: %v", err)
	}
	_, err = a.Messages.Post(as, a.Design, chat.NewMessage{ID: reply, Markdown: "with a file", AttachmentIDs: []uuid.UUID{uuid.NewV7()}})
	if !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a file: %v", err)
	}
	got, err := a.Messages.Post(as, a.Design, chat.NewMessage{ID: reply, Markdown: "done"})
	if err != nil || got.ID != reply || got.ThreadRootID != m.ID || got.AuthorID != agent {
		t.Fatalf("the answer %+v, %v", got.Message, err)
	}
	if ended, ok := a.Invocations.Ended[reply]; !ok || ended.State != chat.AnswerDone {
		t.Errorf("the invocation closed with %+v, %v", ended, ok)
	}
	thread, err := a.History.Replies(a.Ada, m.ID, uuid.UUID{}, 50)
	if err != nil || len(thread.Items) != 1 || thread.Items[0].Markdown != "done" {
		t.Errorf("the thread %+v, %v", thread.Items, err)
	}
	_, err = a.Messages.Post(as, a.Design, chat.NewMessage{ID: uuid.NewV7(), Markdown: "again", ThreadRootID: m.ID})
	if err == nil {
		t.Error("a second answer after its invocation closed")
	}
}

// An external agent's answer mentions the members it names, as every
// other answer does (mentions.OfAnswer): each is recorded and told of it,
// and one who does not read the conversation is not.
func TestAnExternalAgentsAnswerMentionsWhoItNames(t *testing.T) {
	a := assistants.NewAnswers(t)
	agent := uuid.NewV7()
	a.Accounts.Accounts[agent], a.Accounts.Services[agent] = true, true
	a.Invocations.External = &chat.Grant{Reach: chat.ReachMessage}
	a.Post(t, a.Ada, a.Design, chattest.Mention(agent)+" who reviews?", uuid.UUID{})
	reply := a.Invocations.Calls[0].ReplyID
	a.Store.Notices()
	_, err := a.Messages.Post(a.As(agent), a.Design, chat.NewMessage{ID: reply, Markdown: chattest.Mention(a.AdaID) + " and " + chattest.Mention(a.BobID)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.Store.MentionsOfMessage(t.Context(), reply)
	if err != nil || !slices.Equal(got, []uuid.UUID{a.AdaID}) {
		t.Errorf("mentions %v (%v), want ada alone: bob is no member", got, err)
	}
	if told := toldOf(t, a, reply); !slices.Contains(told, a.AdaID.String()+" mention") {
		t.Errorf("told %v, not ada of her mention", told)
	}
}

// Through the API an answer names its call by the reply's id: of an agent
// that is no member it becomes the message; of one that is a member by now
// it is a message of its own that closes the call.
func TestAnAnswerNamesItsCall(t *testing.T) {
	for name, joined := range map[string]bool{"no member": false, "a member by now": true} {
		t.Run(name, func(t *testing.T) {
			a := assistants.NewAnswers(t)
			agent := uuid.NewV7()
			a.Accounts.Accounts[agent], a.Accounts.Services[agent] = true, true
			a.Invocations.External = &chat.Grant{Reach: chat.ReachMessage}
			a.Post(t, a.Ada, a.Design, chattest.Mention(agent)+" look", uuid.UUID{})
			reply := a.Invocations.Calls[0].ReplyID
			if joined {
				if _, err := a.Channels.AddMember(a.Ada, a.Design, agent); err != nil {
					t.Fatal(err)
				}
			}
			got, err := a.Messages.Post(a.As(agent), a.Design, chat.NewMessage{ReplyID: reply, Markdown: "done"})
			if err != nil || (got.ID == reply) == joined {
				t.Fatalf("the answer %v to %v, %v", got.ID, reply, err)
			}
			if ended, ok := a.Invocations.Ended[got.ID]; !ok || ended.State != chat.AnswerDone {
				t.Errorf("the call closed with %+v, %t", ended, ok)
			}
			sentAgain(t, a, agent, reply, got.ID)
		})
	}
}

// sentAgain: the answer to reply sent again returns the answer posted and
// posts nothing.
func sentAgain(t *testing.T, a *assistants.Answers, agent, reply, answer uuid.UUID) {
	t.Helper()
	posted := messagesIn(t, a, a.Design)
	again, err := a.Messages.Post(a.As(agent), a.Design, chat.NewMessage{ReplyID: reply, Markdown: "done"})
	if err != nil || again.ID != answer || messagesIn(t, a, a.Design) != posted {
		t.Errorf("sent again: %v, %v; want the answer %v and nothing posted", again.ID, err, answer)
	}
}

// messagesIn counts what stands at the top of the channel.
func messagesIn(t *testing.T, a *assistants.Answers, channel uuid.UUID) int {
	t.Helper()
	page, err := a.History.Messages(a.Ada, channel, uuid.UUID{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return len(page.Items)
}

// An id that is no open call's of the author posts nothing.
func TestAMessageThatAnswersNoCallIsNotPosted(t *testing.T) {
	a := assistants.NewAnswers(t)
	if _, err := a.Channels.AddMember(a.Ada, a.Design, a.BobID); err != nil {
		t.Fatal(err)
	}
	for _, as := range []uuid.UUID{a.AdaID, a.BobID} {
		_, err := a.Messages.Post(a.As(as), a.Design, chat.NewMessage{ReplyID: uuid.NewV7(), Markdown: "to nothing"})
		if !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("an id of no call: %v", err)
		}
	}
}
