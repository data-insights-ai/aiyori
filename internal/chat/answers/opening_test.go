// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	chatanswers "github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/presence/presencetest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestAMentionOpensAQueuedAnswerInTheThreadAndEnqueuesItsJob(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := a.Post(t, a.Ada, a.General, "Hi "+chattest.Mention(a.Bot)+", and again "+chattest.Mention(a.Bot), uuid.UUID{})
	jobs := a.Store.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("jobs %+v, want one for the mentioned member", jobs)
	}
	j := jobs[0]
	if j.MessageID != m.ID || j.ThreadRootID != m.ID || j.AssistantID != a.Bot || j.RequestedBy != a.AdaID || j.ChannelID != a.General {
		t.Errorf("job %+v", j)
	}
	replies, err := a.History.Replies(a.Ada, m.ID, uuid.UUID{}, 0)
	if err != nil || len(replies.Items) != 1 {
		t.Fatalf("replies %+v, %v", replies.Items, err)
	}
	reply := replies.Items[0]
	if reply.ID != j.ReplyID || reply.AuthorID != a.Bot || reply.Answer.State != chat.AnswerQueued || reply.Markdown != "" {
		t.Errorf("the open answer %+v", reply)
	}
	if got := chattest.Topics(a.Store.Events()); !slices.Equal(got, []string{
		"message.posted " + chat.ChannelTopic(a.General), "mention.added " + chat.UserTopic(a.Bot),
		"message.posted " + chat.ChannelTopic(a.General), "statistics.changed " + identity.AdminsTopic,
	}) {
		t.Errorf("events %v", got)
	}

	// Mentioned in a thread, it answers in that thread.
	inThread := a.Post(t, a.Bob, a.General, "What does "+chattest.Mention(a.Bot)+" think?", m.ID)
	if jobs := a.Store.Jobs(); len(jobs) != 1 || jobs[0].ThreadRootID != m.ID || jobs[0].MessageID != inThread.ID {
		t.Errorf("thread jobs %+v", jobs)
	}
}

func TestOnlyMemberAssistantsAreAskedAndNeverByAnAssistant(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Other)+" "+chattest.Mention(a.AdaID)+" "+chattest.Mention(uuid.NewV7())+" `x`", uuid.UUID{})
	if jobs := a.Store.Jobs(); len(jobs) != 0 {
		t.Errorf("a non-member, a person and an unknown id were asked: %+v", jobs)
	}
	// A private channel's message never reaches an assistant outside it.
	a.Post(t, a.Ada, a.Design, "secret plans for "+chattest.Mention(a.Other), uuid.UUID{})
	if jobs := a.Store.Jobs(); len(jobs) != 0 {
		t.Errorf("an outsider assistant got a private message: %+v", jobs)
	}
	a.Post(t, a.As(a.Bot), a.General, "I think "+chattest.Mention(a.Bot)+" and "+chattest.Mention(a.Other)+" agree", uuid.UUID{})
	if jobs := a.Store.Jobs(); len(jobs) != 0 {
		t.Errorf("an assistant's text set off answers: %+v", jobs)
	}
}

func TestAMessageAsksAtMostSoManyAssistants(t *testing.T) {
	a := assistants.NewAnswers(t)
	var tokens []string
	for range chat.MaxAssistantMentions + 2 {
		id := uuid.NewV7()
		a.Accounts.Accounts[id] = true
		a.Accounts.Assistants[id] = true
		if _, err := a.Channels.AddMember(a.Ada, a.General, id); err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, chattest.Mention(id))
	}
	a.Post(t, a.Ada, a.General, strings.Join(tokens, " "), uuid.UUID{})
	if jobs := a.Store.Jobs(); len(jobs) != chat.MaxAssistantMentions {
		t.Errorf("%d jobs", len(jobs))
	}
}

func TestTheAssistantWritesItsOpenAnswerUntilItCloses(t *testing.T) {
	a := assistants.NewAnswers(t)
	asked := a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" hello", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	bot := a.As(a.Bot)
	if err := a.Writing.WriteAnswer(a.Ada, reply, "not mine", chat.Answer{State: chat.AnswerDone}); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("someone else wrote the answer: %v", err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "Hel", chat.Answer{State: chat.AnswerWriting}); err != nil {
		t.Fatal(err)
	}
	if src, err := a.Service.LinkSource(t.Context(), reply); err != nil || !src.Answer {
		t.Errorf("an open answer: %+v, %v", src, err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "  Hello there.\n", chat.Answer{State: chat.AnswerDone, Problem: chat.ProblemCutOff}); err != nil {
		t.Fatal(err)
	}
	got, err := a.Service.Message(a.Ada, reply)
	if err != nil || got.Markdown != "Hello there." || got.Answer.State != chat.AnswerDone || got.Answer.Problem != chat.ProblemCutOff ||
		got.Answer.For != a.AdaID || got.Answer.To != asked.ID || got.Answer.ClosedAt.IsZero() || got.EditedAt != nil {
		t.Errorf("answer %+v, %v", got, err)
	}
	if src, _ := a.Service.LinkSource(t.Context(), reply); !src.Answer {
		t.Error("a closed answer is no answer")
	}
	if history, _ := a.History.History(a.Ada, reply); len(history) != 1 {
		t.Errorf("the stream left %d versions", len(history))
	}
	events := chattest.Topics(a.Store.Events())
	if !slices.Equal(events[len(events)-2:], []string{"answer.updated " + chat.ChannelTopic(a.General), "answer.updated " + chat.ChannelTopic(a.General)}) {
		t.Errorf("events %v", events)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "again", chat.Answer{State: chat.AnswerWriting}); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("a closed answer was written: %v", err)
	}
}

func TestARemovedAssistantClosesItsAnswerWithoutText(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.Design, chattest.Mention(a.Bot)+" summarize", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	if err := a.Channels.RemoveMember(a.Ada, a.Design, a.Bot); err != nil {
		t.Fatal(err)
	}
	bot := a.As(a.Bot)
	if err := a.Writing.WriteAnswer(bot, reply, "the plans are", chat.Answer{State: chat.AnswerWriting}); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a removed assistant wrote into a private channel: %v", err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "", chat.Answer{State: chat.AnswerFailed, Problem: chat.ProblemNoAccess}); err != nil {
		t.Fatal(err)
	}
	got, err := a.Service.Message(a.Ada, reply)
	if err != nil || got.Answer.Problem != chat.ProblemNoAccess || got.Markdown != "" {
		t.Errorf("answer %+v, %v", got, err)
	}
}

func TestAnAnswerIsCutToTheLengthOfAMessage(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot), uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	if err := a.Writing.WriteAnswer(a.As(a.Bot), reply, strings.Repeat("é", 40010), chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.Service.Message(a.Ada, reply); len([]rune(got.Markdown)) != 40000 {
		t.Errorf("%d characters", len([]rune(got.Markdown)))
	}
}

// @channel and @here reach the assistant as a member, but never ask it:
// without presence @here reaches every member, with it who is online,
// and an assistant is never online.
func TestABroadcastNeverAsksAnAssistant(t *testing.T) {
	t.Run("without presence", func(t *testing.T) {
		a := assistants.NewAnswers(t)
		a.Post(t, a.Ada, a.General, "<@channel> release at noon", uuid.UUID{})
		a.Post(t, a.Ada, a.General, "<@here> who is around?", uuid.UUID{})
		noJobs(t, a)
		asksTheNamedOne(t, a)
	})
	t.Run("with presence", func(t *testing.T) {
		a := assistants.NewAnswers(t)
		live := presence.New(a.Service, a.Store, presence.WithLive(presencetest.NewLive(time.Now), &presencetest.Publisher{}))
		a.Service.SetPresence(live)
		for _, id := range []uuid.UUID{a.BobID, a.Bot} {
			if err := live.Connected(t.Context(), presence.Connection{UserID: id, ID: "tab"}); err != nil {
				t.Fatal(err)
			}
		}
		a.Post(t, a.Ada, a.General, "<@here> who is around?", uuid.UUID{})
		noJobs(t, a)
		page, err := a.Channels.MyChannels(a.Bob, uuid.UUID{}, 0, nil)
		if err != nil || len(page.Items) != 1 || page.Items[0].Mentions != 1 {
			t.Errorf("bob, online, is mentioned once: %+v, %v", page.Items, err)
		}
		asksTheNamedOne(t, a)
	})
}

func noJobs(t *testing.T, a *assistants.Answers) {
	t.Helper()
	if jobs := a.Store.Jobs(); len(jobs) != 0 {
		t.Errorf("a broadcast asked an assistant: %+v", jobs)
	}
}

// asksTheNamedOne: an assistant named beside @here is asked, only it.
func asksTheNamedOne(t *testing.T, a *assistants.Answers) {
	t.Helper()
	a.Post(t, a.Ada, a.General, "<@here> and "+chattest.Mention(a.Bot), uuid.UUID{})
	if jobs := a.Store.Jobs(); len(jobs) != 1 || jobs[0].AssistantID != a.Bot {
		t.Errorf("the named assistant beside @here: %+v", jobs)
	}
}

// Disabling an assistant stops its running answer at the next write; it
// may still close the answer, so the thread says why.
func TestADisabledAssistantStopsAtItsNextWrite(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" hello", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	bot := a.As(a.Bot)
	if err := a.Writing.WriteAnswer(bot, reply, "Hel", chat.Answer{State: chat.AnswerWriting}); err != nil {
		t.Fatal(err)
	}
	a.Accounts.Accounts[a.Bot] = false
	if err := a.Writing.WriteAnswer(bot, reply, "Hello", chat.Answer{State: chat.AnswerWriting}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a disabled assistant wrote text: %v", err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "", chat.Answer{State: chat.AnswerWriting}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a disabled assistant kept writing: %v", err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "", chat.Answer{State: chat.AnswerFailed, Problem: chat.ProblemDisabled}); err != nil {
		t.Fatal(err)
	}
	if got, err := a.Service.Message(a.Ada, reply); err != nil || got.Markdown != "Hel" || got.Answer.Problem != chat.ProblemDisabled {
		t.Errorf("answer %+v, %v", got, err)
	}
}

func TestStaleAnswersAreTheOpenOnesOpenedBefore(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" one", uuid.UUID{})
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" two", uuid.UUID{})
	jobs := a.Store.Jobs()
	if err := a.Writing.WriteAnswer(a.As(a.Bot), jobs[1].ReplyID, "", chat.Answer{State: chat.AnswerFailed, Problem: chat.ProblemFailed}); err != nil {
		t.Fatal(err)
	}
	if stale, err := a.Writing.StaleAnswers(t.Context(), time.Now().Add(-time.Hour)); err != nil || len(stale) != 0 {
		t.Errorf("too young: %+v, %v", stale, err)
	}
	stale, err := a.Writing.StaleAnswers(t.Context(), time.Now().Add(time.Hour))
	if err != nil || len(stale) != 1 || stale[0] != (chatanswers.OpenAnswer{ReplyID: jobs[0].ReplyID, AssistantID: a.Bot}) {
		t.Errorf("stale %+v, %v", stale, err)
	}
}
