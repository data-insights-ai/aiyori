// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The assistant shows the steps of its run on its open answer: each once
// in a row, the newest kept, nobody else's and none once it closed.
func TestTheAssistantShowsTheStepsOfItsRun(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" convert the report", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	bot := a.As(a.Bot)
	if err := a.Writing.StepAnswer(a.Ada, reply, chat.AnswerStep{Text: "mine"}); !errors.Is(err, chat.ErrForbidden) && !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("someone else showed a step: %v", err)
	}
	if err := a.Writing.StepAnswer(bot, reply, chat.AnswerStep{}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an empty step: %v", err)
	}
	for _, s := range []chat.AnswerStep{{Tool: "run_skill_script"}, {Tool: "run_skill_script"}, {Text: strings.Repeat("x", 300)}} {
		if err := a.Writing.StepAnswer(bot, reply, s); err != nil {
			t.Fatal(err)
		}
	}
	got, err := a.Service.Message(a.Ada, reply)
	steps := got.Answer.Steps
	if err != nil || len(steps) != 2 || steps[0].Tool != "run_skill_script" || len([]rune(steps[1].Text)) != chat.MaxStepText || steps[1].At.IsZero() {
		t.Fatalf("steps %+v, %v", steps, err)
	}
	if events := chattest.Topics(a.Store.Events()); len(events) == 0 || events[len(events)-1] != "answer.updated "+chat.ChannelTopic(a.General) {
		t.Errorf("events %v", events)
	}
	for i := range chat.MaxAnswerSteps {
		if err := a.Writing.StepAnswer(bot, reply, chat.AnswerStep{Text: "step " + strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ = a.Service.Message(a.Ada, reply)
	if n := len(got.Answer.Steps); n != chat.MaxAnswerSteps || got.Answer.Steps[n-1].Text != "step 49" {
		t.Errorf("%d steps, the last %+v", n, got.Answer.Steps[n-1])
	}
	if err := a.Writing.WriteAnswer(bot, reply, "Done.", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if err := a.Writing.StepAnswer(bot, reply, chat.AnswerStep{Text: "late"}); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("a step on a closed answer: %v", err)
	}
}

// The person an answer is for cancels it, and no one else who does not
// manage the channel; it closes, keeps what it has, and the work role is
// told to end its run.
func TestThePersonWhoAskedCancelsTheAnswer(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" convert the report", uuid.UUID{})
	j := a.Store.Jobs()[0]
	if err := a.Writing.WriteAnswer(a.As(a.Bot), j.ReplyID, "Working on it", chat.Answer{State: chat.AnswerWriting}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Writing.StopAnswer(a.Bob, j.ReplyID, chat.ProblemCanceled); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member who neither asked nor manages the channel stopped it: %v", err)
	}
	if _, err := a.Writing.StopAnswer(a.Ada, j.ReplyID, chat.ProblemFailed); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a stop as failed: %v", err)
	}
	a.Store.Notices()
	got, err := a.Writing.StopAnswer(a.Ada, j.ReplyID, chat.ProblemCanceled)
	if err != nil || got.Answer.State != chat.AnswerFailed || got.Answer.Problem != chat.ProblemCanceled || got.Answer.StoppedBy != a.AdaID ||
		got.Answer.ClosedAt.IsZero() || got.Markdown != "Working on it" {
		t.Fatalf("stopped %+v, %v", got.Answer, err)
	}
	if stops := a.Store.Stops(); len(stops) != 1 || stops[0] != (answers.StopJob{ReplyID: j.ReplyID, AssistantID: a.Bot}) {
		t.Errorf("stop jobs %+v", stops)
	}
	if n := a.Store.Notices(); len(n) != 0 {
		t.Errorf("the person who stopped it was told: %+v", n)
	}
	if err := a.Writing.WriteAnswer(a.As(a.Bot), j.ReplyID, "more", chat.Answer{State: chat.AnswerWriting}); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("the run wrote on after the stop: %v", err)
	}
	if _, err := a.Writing.StopAnswer(a.Ada, j.ReplyID, chat.ProblemTakenOver); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("a second stop: %v", err)
	}
}

// An owner of the channel takes over someone else's answer; the person it
// was for hears that it ended.
func TestAnOwnerOfTheChannelTakesOverAnAnswer(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Bob, a.General, chattest.Mention(a.Bot)+" convert the report", uuid.UUID{})
	j := a.Store.Jobs()[0]
	a.Store.Notices()
	got, err := a.Writing.StopAnswer(a.Ada, j.ReplyID, chat.ProblemTakenOver)
	if err != nil || got.Answer.Problem != chat.ProblemTakenOver || got.Answer.StoppedBy != a.AdaID {
		t.Fatalf("taken over %+v, %v", got.Answer, err)
	}
	told := false
	for _, n := range a.Store.Notices() {
		if r, ok := n.(notify.Request); ok && len(r.Recipients) == 1 && r.Recipients[0].UserID == a.BobID {
			told = true
		}
	}
	if !told {
		t.Error("the person it was for was not told")
	}
	if _, err := a.Writing.StopAnswer(a.Ada, uuid.NewV7(), chat.ProblemCanceled); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an unknown answer: %v", err)
	}
}

// A deleted answer keeps no steps of its run.
func TestADeletedAnswerKeepsNoSteps(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" convert the report", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	if err := a.Writing.StepAnswer(a.As(a.Bot), reply, chat.AnswerStep{Text: "Reading the report"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Messages.Delete(a.Ada, reply); err != nil {
		t.Fatal(err)
	}
	if got, err := a.Service.Message(a.Ada, reply); err != nil || !got.Deleted() || len(got.Answer.Steps) != 0 {
		t.Errorf("deleted answer %+v, %v", got.Answer, err)
	}
}

// A key limited to other channels finds no answer to stop, whether it
// cancels or takes over, even one its person asked for.
func TestAKeyLimitedToOtherChannelsCannotStopAnAnswer(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" convert the report", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: a.AdaID, Role: identity.RoleMember, Channels: []uuid.UUID{a.Design}})
	for _, how := range []chat.AnswerProblem{chat.ProblemCanceled, chat.ProblemTakenOver} {
		if _, err := a.Writing.StopAnswer(key, reply, how); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("%s with a key of another channel: %v", how, err)
		}
	}
	if stops := a.Store.Stops(); len(stops) != 0 {
		t.Errorf("stop jobs %+v", stops)
	}
}

// In a direct conversation only the person an answer is for stops it: an
// admin of the workspace in it, or the assistant, does not.
func TestInADirectConversationOnlyThePersonAskedStopsTheAnswer(t *testing.T) {
	a := assistants.NewAnswers(t)
	group, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.Bot, a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	a.Post(t, a.Ada, group.ID, chattest.Mention(a.Bot)+" convert the report", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	admin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: a.BobID, Role: identity.RoleAdmin})
	for _, ctx := range []context.Context{admin, a.As(a.Bot)} {
		for _, how := range []chat.AnswerProblem{chat.ProblemCanceled, chat.ProblemTakenOver} {
			if _, err := a.Writing.StopAnswer(ctx, reply, how); !errors.Is(err, chat.ErrForbidden) {
				t.Errorf("%s by someone it is not for: %v", how, err)
			}
		}
	}
	if _, err := a.Writing.StopAnswer(a.Ada, reply, chat.ProblemCanceled); err != nil {
		t.Errorf("the person it is for: %v", err)
	}
}
