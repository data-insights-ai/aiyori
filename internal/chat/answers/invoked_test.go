// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// An external agent that is no member answers by posting its reply under
// the reply's id: text only, in the thread of the message that asked,
// which closes the invocation; any other message of it, a second answer
// and one with a file are refused, and a member's post is unchanged.
func TestAnExternalAgentAnswersIntoItsReplyOnly(t *testing.T) {
	a := chattest.NewAnswers(t)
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
