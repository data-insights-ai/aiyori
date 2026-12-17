// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// An answer held for the person who asked takes no text from its
// assistant; it waits for their review, and they post the text they saw
// (the thread hears of it) or keep it (nobody else hears of it).
func TestAHeldAnswerReachesTheConversationOnlyAsItsPersonPostsIt(t *testing.T) {
	a := assistants.NewAnswers(t)
	root := a.Post(t, a.Bob, a.General, "Release today?", uuid.UUID{})
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" what did Grace write me?", root.ID)
	reply := a.Store.Jobs()[0].ReplyID
	bot := a.As(a.Bot)
	if err := a.Writing.HoldAnswer(t.Context(), reply, a.BobID); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("held for someone it is not for: %v", err)
	}
	if err := a.Writing.HoldAnswer(t.Context(), reply, a.AdaID); err != nil {
		t.Fatal(err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "Grace wrote: 40 seats.", chat.Answer{State: chat.AnswerDone}); !errors.Is(err, chat.ErrAnswerHeld) {
		t.Fatalf("the assistant wrote a held answer's text: %v", err)
	}
	if err := a.Writing.ReleaseAnswer(a.Ada, reply, a.AdaID, "Too early."); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("released before it waits for review: %v", err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "", chat.Answer{State: chat.AnswerWaiting, WaitingFor: chat.WaitingReview}); err != nil {
		t.Fatal(err)
	}
	a.Store.Notices()
	if err := a.Writing.ReleaseAnswer(a.Bob, reply, a.BobID, "Not his."); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("someone else released it: %v", err)
	}
	if err := a.Writing.ReleaseAnswer(a.Ada, reply, a.AdaID, "Grace wrote: 40 seats."); err != nil {
		t.Fatal(err)
	}
	m, err := a.Store.MessageByID(t.Context(), reply)
	versions, _ := a.Store.VersionsOfMessage(t.Context(), reply)
	if err != nil || m.Answer.State != chat.AnswerDone || len(versions) != 1 || versions[0].Markdown != "Grace wrote: 40 seats." {
		t.Fatalf("%+v %+v %v", m.Answer, versions, err)
	}
	want := []string{a.AdaID.String() + " threadReply", a.BobID.String() + " threadReply"}
	slices.Sort(want)
	if got := a.Notices(t, reply); !slices.Equal(got, want) {
		t.Errorf("posting told %v", got)
	}
}

func TestAKeptAnswerTellsNobody(t *testing.T) {
	a := assistants.NewAnswers(t)
	root := a.Post(t, a.Bob, a.General, "Release today?", uuid.UUID{})
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" what did Grace write me?", root.ID)
	reply := a.Store.Jobs()[0].ReplyID
	if err := a.Writing.HoldAnswer(t.Context(), reply, a.AdaID); err != nil {
		t.Fatal(err)
	}
	if err := a.Writing.WriteAnswer(a.As(a.Bot), reply, "", chat.Answer{State: chat.AnswerWaiting, WaitingFor: chat.WaitingReview}); err != nil {
		t.Fatal(err)
	}
	a.Store.Notices()
	if err := a.Writing.KeepAnswerPrivate(t.Context(), reply, a.AdaID); err != nil {
		t.Fatal(err)
	}
	m, _ := a.Store.MessageByID(t.Context(), reply)
	if m.Answer.State != chat.AnswerDone || m.Answer.Problem != chat.ProblemKeptPrivate || m.Answer.HeldFor != a.AdaID {
		t.Errorf("%+v", m.Answer)
	}
	if notices := a.Store.Notices(); len(notices) != 1 || notices[0] != (notify.Gone{MessageID: reply, ChannelID: a.General}) {
		t.Errorf("keeping told %+v", notices)
	}
}

// A held answer shows nothing more to the conversation: no step, which
// everyone reads, and no file.
func TestAHeldAnswerTakesNoStepNorFile(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" what did Grace write me?", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	bot := a.As(a.Bot)
	if err := a.Writing.StepAnswer(bot, reply, chat.AnswerStep{Text: "Searching your mail"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Writing.HoldAnswer(t.Context(), reply, a.AdaID); err != nil {
		t.Fatal(err)
	}
	if err := a.Writing.StepAnswer(bot, reply, chat.AnswerStep{Text: "Grace wrote: 40 seats"}); !errors.Is(err, chat.ErrAnswerHeld) {
		t.Errorf("a step on a held answer: %v", err)
	}
	shot := chat.Upload{Name: "mail.jpeg", ContentType: "image/jpeg", Body: bytes.NewReader([]byte{0xff, 0xd8, 0xff})}
	if _, err := a.Writing.AttachToAnswer(bot, reply, shot); !errors.Is(err, chat.ErrAnswerHeld) {
		t.Errorf("a file on a held answer: %v", err)
	}
	m, err := a.Store.MessageByID(t.Context(), reply)
	if err != nil || len(m.Answer.Steps) != 1 {
		t.Errorf("steps %+v: %v", m.Answer.Steps, err)
	}
}
