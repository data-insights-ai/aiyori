// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// In a direct conversation of a person with their assistant every message
// asks it, without a mention; it answers in the conversation, reads the
// conversation, and the run is the person's own use (docs/explanation/assistants.md#who-pays).
func TestADirectConversationWithAnAssistantAsksItWithEveryMessage(t *testing.T) {
	a := newAnswers(t)
	mine := a.create(a.ada, assistant.OwnerMe, "Mine")
	direct, err := a.chats.OpenDirect(a.ada, []uuid.UUID{mine.ID})
	if err != nil {
		t.Fatal(err)
	}
	say := func(text string) chat.AnswerJob {
		t.Helper()
		if _, err := a.chats.Post(a.ada, direct.ID, chat.NewMessage{Markdown: text}); err != nil {
			t.Fatal(err)
		}
		jobs := a.chatStore.Jobs()
		if len(jobs) != 1 || jobs[0].Asked != chat.AskedByDirect || jobs[0].ThreadRootID != (uuid.UUID{}) {
			t.Fatalf("jobs %+v", jobs)
		}
		if err := a.answerer().Answer(t.Context(), jobs[0]); err != nil {
			t.Fatal(err)
		}
		return jobs[0]
	}
	say("remember the milk")
	j := say("what did I ask you to remember?")
	if got := a.reply(j); got.ThreadRootID != (uuid.UUID{}) || got.Markdown != "Hello there." || got.Answer.State != chat.AnswerDone {
		t.Errorf("answer in the conversation %+v", got)
	}
	calls := a.writer.Calls()
	if len(calls) != 2 || !strings.Contains(promptOf(calls[1]), "remember the milk") || !strings.Contains(promptOf(calls[1]), "Hello there.") {
		t.Errorf("the second answer read %+v", calls)
	}
	if run, ok := a.runs.Recorded(j.ReplyID); !ok || run.Trigger != runs.TriggerDirect || run.Payer != runs.PayerPersonal {
		t.Errorf("run %+v", run)
	}
}

// A fact from the start of a long direct conversation reaches the model:
// 40 exchanges were more than the 50 messages and 8000 tokens it read
// before, which dropped the start silently.
func TestALongDirectConversationKeepsItsEarlyFact(t *testing.T) {
	a := newAnswers(t)
	mine := a.create(a.ada, assistant.OwnerMe, "Mine")
	direct, err := a.chats.OpenDirect(a.ada, []uuid.UUID{mine.ID})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		text := "small talk number " + strings.Repeat("x", 200)
		if i == 0 {
			text = "my locker code is zebra-kumquat"
		}
		if _, err := a.chats.Post(a.ada, direct.ID, chat.NewMessage{Markdown: text}); err != nil {
			t.Fatal(err)
		}
		jobs := a.chatStore.Jobs()
		if err := a.answerer().Answer(t.Context(), jobs[len(jobs)-1]); err != nil {
			t.Fatal(err)
		}
	}
	calls := a.writer.Calls()
	if got := calls[len(calls)-1]; !strings.Contains(promptOf(got), "zebra-kumquat") {
		t.Errorf("the early fact is lost: %d characters sent", len(promptOf(got)))
	}
}
