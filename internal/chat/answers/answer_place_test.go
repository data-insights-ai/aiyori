// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
)

// An answer that waits for a sandbox shows its run's place, told to
// readers; one that no longer waits for it keeps no place, and nobody but
// its assistant places it.
func TestAWaitingAnswerShowsItsPlaceInTheQueue(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" convert this", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	bot := a.As(a.Bot)
	if err := a.Writing.WriteAnswer(bot, reply, "", chat.Answer{State: chat.AnswerWaiting, WaitingFor: chat.WaitingSandbox, Place: 3}); err != nil {
		t.Fatal(err)
	}
	a.Store.Events()
	if err := a.Writing.PlaceAnswer(bot, reply, 1); err != nil {
		t.Fatal(err)
	}
	m, err := a.Service.Message(a.Ada, reply)
	if err != nil || m.Answer.Place != 1 || m.Answer.WaitingFor != chat.WaitingSandbox {
		t.Fatalf("answer %+v, %v", m.Answer, err)
	}
	if events := a.Store.Events(); len(events) != 1 || events[0].Type != chat.AnswerUpdated {
		t.Errorf("events %+v", events)
	}
	if err := a.Writing.PlaceAnswer(a.Ada, reply, 2); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("someone else placed it: %v", err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "Done.", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	a.Store.Events()
	if err := a.Writing.PlaceAnswer(bot, reply, 1); err != nil {
		t.Fatal(err)
	}
	if m, _ := a.Service.Message(a.Ada, reply); m.Answer.Place != 0 || len(a.Store.Events()) != 0 {
		t.Errorf("a closed answer was placed: %+v", m.Answer)
	}
}
