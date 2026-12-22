// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// direct opens a direct conversation of the caller with others and posts
// the texts in it as the caller, returning the conversation and the jobs
// the last text started.
func (a *rig) direct(ctx context.Context, others []uuid.UUID, texts ...string) (uuid.UUID, []chat.AnswerJob) {
	a.t.Helper()
	c, err := a.chats.OpenDirect(ctx, others)
	if err != nil {
		a.t.Fatal(err)
	}
	var jobs []chat.AnswerJob
	for _, text := range texts {
		if _, err := a.chats.Post(ctx, c.ID, chat.NewMessage{Markdown: text}); err != nil {
			a.t.Fatal(err)
		}
		jobs = a.chatStore.Jobs()
	}
	return c.ID, jobs
}

// In a direct conversation of two people, a member asks an assistant they
// may bring in by mention, as in a channel: it answers in the message's
// thread for both to read, from the conversation up to the message, as a
// mention billed for a direct conversation, though it never joins. While
// its answer is open it reads and writes there; once it is closed it
// reads nothing more, and it was offered no tool that acts later or
// reacts (docs/explanation/assistants.md#who-pays).
func TestAMemberAsksAnAssistantInADirectConversationOfPeople(t *testing.T) {
	a := newAnswers(t)
	bob, bobID := a.member()
	dm, jobs := a.direct(a.ada, []uuid.UUID{bobID}, "the launch moves to Friday", "summarize this "+mention(a.helper.ID))
	if len(jobs) != 1 || jobs[0].Asked != chat.AskedByMention || jobs[0].AssistantID != a.helper.ID {
		t.Fatalf("jobs %+v", jobs)
	}
	j := jobs[0]
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	got, err := a.chats.Message(bob, j.ReplyID)
	if err != nil || got.Markdown != "Hello there." || got.Answer.State != chat.AnswerDone || got.ThreadRootID != j.MessageID {
		t.Fatalf("bob reads the answer %+v, %v", got, err)
	}
	calls := a.writer.Calls()
	if len(calls) != 1 || !strings.Contains(promptOf(calls[0]), "the launch moves to Friday") {
		t.Fatalf("the answer read %+v", calls)
	}
	for _, spec := range calls[0].Tools {
		if slices.Contains([]string{"react", "propose_entries", "schedule_followup", "schedule_task", "search_workspace", "show_form"}, spec.Name) {
			t.Errorf("a visitor is offered %s", spec.Name)
		}
	}
	if run, ok := a.runs.Recorded(j.ReplyID); !ok || run.Trigger != runs.TriggerMention {
		t.Errorf("run %+v", run)
	}
	members, err := a.chats.Members(a.ada, dm)
	if err != nil || slices.ContainsFunc(members, func(m chat.Member) bool { return m.UserID == a.helper.ID }) {
		t.Errorf("the assistant joined: %+v, %v", members, err)
	}
	as := assistant.AsAssistant(t.Context(), a.helper.ID)
	if _, err := a.chats.Messages(as, dm, uuid.UUID{}, 10); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("after its answer the assistant reads the conversation: %v", err)
	}
	if _, err := a.chats.Post(as, dm, chat.NewMessage{Markdown: "hi"}); err == nil {
		t.Error("the assistant posts in the conversation")
	}
}

// A guest asks no assistant in a direct conversation (docs/explanation/guests.md), and
// someone else's personal assistant is asked by nobody but its owner and
// admins, and named without a word, so the mention reveals no account.
func TestADirectConversationAsksOnlyAssistantsTheAuthorMayBringIn(t *testing.T) {
	a := newAnswers(t)
	guest, guestID := a.account(identity.KindPerson, identity.RoleGuest)
	dm, _ := a.direct(a.ada, []uuid.UUID{guestID}, "hello")
	if _, err := a.chats.Post(guest, dm, chat.NewMessage{Markdown: "hi " + mention(a.helper.ID)}); err != nil {
		t.Fatal(err)
	}
	if jobs := a.chatStore.Jobs(); len(jobs) != 0 {
		t.Errorf("a guest asked %+v", jobs)
	}
	bob, bobID := a.member()
	bobs := a.create(bob, assistant.OwnerMe, "Bob's")
	_, jobs := a.direct(a.ada, []uuid.UUID{bobID}, "ask "+mention(bobs.ID))
	if len(jobs) != 0 {
		t.Errorf("ada asked bob's assistant %+v", jobs)
	}
	view, err := a.chats.Post(a.ada, dm, chat.NewMessage{Markdown: "again " + mention(bobs.ID)})
	if err != nil || len(view.NotAsked) != 0 {
		t.Errorf("the mention tells of bob's assistant: %+v, %v", view.NotAsked, err)
	}
}

// An assistant asked in a direct conversation it is no member of reads it
// only up to the message that asked (docs/explanation/assistants.md#who-pays): read_thread refuses a
// later message and leaves out the replies written after the ask, even
// when the model asks for them.
func TestAVisitorReadsNoThreadPastTheAsk(t *testing.T) {
	a := newAnswers(t)
	bob, bobID := a.member()
	dm, _ := a.direct(a.ada, []uuid.UUID{bobID}, "the plan")
	root, err := a.chats.Messages(a.ada, dm, uuid.UUID{}, 1)
	if err != nil || len(root.Items) != 1 {
		t.Fatal(root, err)
	}
	if _, err := a.chats.Post(bob, dm, chat.NewMessage{Markdown: "an early reply", ThreadRootID: root.Items[0].ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.chats.Post(a.ada, dm, chat.NewMessage{Markdown: "summarize " + mention(a.helper.ID)}); err != nil {
		t.Fatal(err)
	}
	j := a.chatStore.Jobs()[0]
	if _, err := a.chats.Post(bob, dm, chat.NewMessage{Markdown: "a late reply", ThreadRootID: root.Items[0].ID}); err != nil {
		t.Fatal(err)
	}
	later, err := a.chats.Post(bob, dm, chat.NewMessage{Markdown: "a later secret"})
	if err != nil {
		t.Fatal(err)
	}
	a.writer = &assistanttest.Writer{Pieces: []string{"Done."}, Rounds: []assistanttest.Round{{Calls: []runs.ToolCall{
		{ID: "1", Name: "read_thread", Input: map[string]any{"message": root.Items[0].ID.String()}},
		{ID: "2", Name: "read_thread", Input: map[string]any{"message": later.ID.String()}},
	}}}}
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	results := a.writer.Calls()[1].Turns[0].Results
	if r := results[0]; r.IsError || !strings.Contains(r.Content, "an early reply") || strings.Contains(r.Content, "a late reply") {
		t.Errorf("the thread read %+v", r)
	}
	if r := results[1]; !r.IsError || strings.Contains(r.Content, "secret") {
		t.Errorf("a later message read %+v", r)
	}
}
