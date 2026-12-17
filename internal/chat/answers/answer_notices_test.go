// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

func TestADoneAnswerTellsWhoAskedAndTheThreadOnce(t *testing.T) {
	a := assistants.NewAnswers(t)
	root := a.Post(t, a.Bob, a.General, "Release today?", uuid.UUID{})
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" what is left?", root.ID)
	reply := a.Store.Jobs()[0].ReplyID
	a.Store.Notices()
	bot := a.As(a.Bot)
	if err := a.Writing.WriteAnswer(bot, reply, "Two reviews.", chat.Answer{State: chat.AnswerWriting}); err != nil {
		t.Fatal(err)
	}
	if got := a.Notices(t, reply); len(got) != 0 {
		t.Errorf("an open answer told %v", got)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	want := []string{a.AdaID.String() + " threadReply", a.BobID.String() + " threadReply"}
	slices.Sort(want)
	if got := a.Notices(t, reply); !slices.Equal(got, want) {
		t.Errorf("a done answer told %v, want the asker and the thread's other participant, not the assistant", got)
	}
}

func TestAFailedAnswerTellsOnlyWhoAskedAsNewsOfAnAssistant(t *testing.T) {
	a := assistants.NewAnswers(t)
	root := a.Post(t, a.Bob, a.General, "Release today?", uuid.UUID{})
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" what is left?", root.ID)
	reply := a.Store.Jobs()[0].ReplyID
	a.Store.Notices()
	if err := a.Writing.WriteAnswer(a.As(a.Bot), reply, "", chat.Answer{State: chat.AnswerFailed, Problem: chat.ProblemUnavailable}); err != nil {
		t.Fatal(err)
	}
	if got := a.Notices(t, reply); !slices.Equal(got, []string{a.AdaID.String() + " assistant"}) {
		t.Errorf("a failed answer told %v, want the asker alone, as news of an assistant", got)
	}
}

func TestAWaitingAnswerTellsWhoAskedUntilItGoesOn(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" react, please", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	a.Store.Notices()
	bot := a.As(a.Bot)
	if err := a.Writing.WriteAnswer(bot, reply, "I will react.", chat.Answer{State: chat.AnswerWaiting}); err != nil {
		t.Fatal(err)
	}
	notices := a.Store.Notices()
	r, ok := notices[0].(notify.Request)
	if len(notices) != 1 || !ok || r.Answer != notify.AnswerWaiting || r.MessageID != reply || r.ActorID != a.Bot ||
		!slices.Equal(r.Recipients, []notify.Recipient{{UserID: a.AdaID, Source: notify.Source("assistant")}}) {
		t.Fatalf("waiting told %+v", notices)
	}
	// The sweep of answers left open leaves a waiting one alone.
	if stale, err := a.Writing.StaleAnswers(t.Context(), time.Now().Add(time.Hour)); err != nil || len(stale) != 0 {
		t.Errorf("stale %+v, %v", stale, err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "", chat.Answer{State: chat.AnswerWriting}); err != nil {
		t.Fatal(err)
	}
	if notices := a.Store.Notices(); len(notices) != 1 || notices[0] != (notify.Gone{MessageID: reply, ChannelID: a.General}) {
		t.Errorf("going on told %+v, want the waiting news gone", notices)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "", chat.Answer{State: chat.AnswerFailed, Problem: chat.ProblemNotConfirmed}); err != nil {
		t.Fatal(err)
	}
	if r, ok := a.Store.Notices()[0].(notify.Request); !ok || r.Answer != notify.AnswerFailed {
		t.Errorf("failing told %+v", r)
	}
}

// toldOf is who the committed notify requests of reply tell, as
// "recipient source", each request checked to be one person's.
func toldOf(t *testing.T, a *assistants.Answers, reply uuid.UUID) []string {
	t.Helper()
	var out []string
	for _, n := range a.Store.Notices() {
		r, ok := n.(notify.Request)
		if !ok || r.MessageID != reply || len(r.Recipients) != 1 {
			t.Errorf("notice %+v is not one person's of the answer", n)
			continue
		}
		out = append(out, r.Recipients[0].UserID.String()+" "+string(r.Recipients[0].Source))
	}
	slices.Sort(out)
	return out
}

// A done answer mentions the people it names, as a person's message does,
// once: while it streams it tells nobody, and whom it mentions is not
// told of it as a reply again. Groups, the channel and code mention
// nobody.
func TestADoneAnswerMentionsThePeopleItNames(t *testing.T) {
	a := assistants.NewAnswers(t)
	root := a.Post(t, a.Ada, a.General, "Release today?", uuid.UUID{})
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" who reviews?", root.ID)
	reply := a.Store.Jobs()[0].ReplyID
	a.Store.Notices()
	bot := a.As(a.Bot)
	text := chattest.Mention(a.BobID) + " reviews; <@channel>, <@here> and <@group:" + uuid.NewV7().String() +
		"> hear nothing, nor `" + chattest.Mention(a.AdaID) + "`."
	if err := a.Writing.WriteAnswer(bot, reply, text, chat.Answer{State: chat.AnswerWriting}); err != nil {
		t.Fatal(err)
	}
	if got, err := a.Store.MentionsOfMessage(t.Context(), reply); err != nil || len(got) != 0 || len(a.Store.Notices()) != 0 {
		t.Errorf("a streaming answer mentions %v (%v)", got, err)
	}
	if err := a.Writing.WriteAnswer(bot, reply, "", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if got, err := a.Store.MentionsOfMessage(t.Context(), reply); err != nil || !slices.Equal(got, []uuid.UUID{a.BobID}) {
		t.Errorf("the done answer mentions %v (%v), want bob", got, err)
	}
	if b, err := a.Store.BroadcastOf(t.Context(), reply); err != nil || b != "" {
		t.Errorf("the done answer broadcasts %q (%v)", b, err)
	}
	want := []string{a.AdaID.String() + " threadReply", a.BobID.String() + " mention"}
	slices.Sort(want)
	if got := toldOf(t, a, reply); !slices.Equal(got, want) {
		t.Errorf("told %v, want %v", got, want)
	}
}

// An answer in a private channel mentions nobody who cannot read it.
func TestAnAnswerMentionsOnlyWhoReadsTheChannel(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.Design, chattest.Mention(a.Bot)+" who reviews?", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	err := a.Writing.WriteAnswer(a.As(a.Bot), reply, chattest.Mention(a.BobID)+" and "+chattest.Mention(a.AdaID), chat.Answer{State: chat.AnswerDone})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := a.Store.MentionsOfMessage(t.Context(), reply); err != nil || !slices.Equal(got, []uuid.UUID{a.AdaID}) {
		t.Errorf("mentions %v (%v), want ada alone: bob is no member", got, err)
	}
}

// An answer is posted empty when it opens and becomes news when it
// closes: web push dates its push from then (messages.Service.Posted),
// so an answer that took 20 minutes still pushes, naming the assistant.
func TestALongAnswerIsNewsWhenItCloses(t *testing.T) {
	now := time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC)
	a := assistants.NewAnswers(t, chat.WithClock(func() time.Time { return now }))
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" sum up the week", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	open, err := a.Messages.Posted(t.Context(), reply)
	if err != nil || !open.At.Equal(now) || open.AuthorID != a.Bot {
		t.Fatalf("an open answer posted %+v, %v; want at %v by the assistant", open, err, now)
	}
	now = now.Add(20 * time.Minute)
	if err := a.Writing.WriteAnswer(a.As(a.Bot), reply, "Done.", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	closed, err := a.Messages.Posted(t.Context(), reply)
	if err != nil || !closed.At.Equal(now) {
		t.Errorf("a closed answer is news at %v, %v; want when it closed, %v", closed.At, err, now)
	}
}

// An answer is posted empty, so whoever has the conversation open marks
// it read as it opens. It is news when it closes after that mark: unread
// for chat, notify and web push, until the conversation is marked again,
// as an open tab does when the answer closes. Nobody's read position
// moves back.
func TestAnAnswerThatClosedAfterTheMarkIsUnreadUntilTheNextOne(t *testing.T) {
	a, marks, now, unread := answerNews(t)
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.Bot})
	if err != nil {
		t.Fatal(err)
	}
	a.Post(t, a.Ada, direct.ID, "sum up the week", uuid.UUID{})
	reply := a.Store.Jobs()[0].ReplyID
	if err := marks.MarkRead(a.Ada, direct.ID, reply); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	a.Store.Notices()
	if err := a.Writing.WriteAnswer(a.As(a.Bot), reply, "Done.", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if !unread(direct.ID, uuid.UUID{}, reply) {
		t.Error("the answer that closed after the mark is read")
	}
	if read, err := a.Service.ReadStates(t.Context(), direct.ID, uuid.UUID{}, reply, []uuid.UUID{a.AdaID}); err != nil || read[a.AdaID] {
		t.Errorf("notify hears it read: %v, %v", read, err)
	}
	if !slices.ContainsFunc(a.Store.Notices(), func(m notify.Message) bool {
		r, ok := m.(notify.Request)
		return ok && r.MessageID == reply && r.NewsAt.Equal(*now)
	}) {
		t.Error("the request does not date the news from the close")
	}
	*now = now.Add(time.Second)
	if err := marks.MarkRead(a.Ada, direct.ID, reply); err != nil {
		t.Fatal(err)
	}
	if unread(direct.ID, uuid.UUID{}, reply) {
		t.Error("the answer is unread after the conversation was marked again")
	}
}

// The mark records a time and never moves the read position back: a reply
// posted while an answer is open, and read, stays read when it closes.
func TestAReplyReadWhileAnAnswerWasOpenStaysRead(t *testing.T) {
	a, marks, now, unread := answerNews(t)
	root := a.Post(t, a.Bob, a.General, "Release today?", uuid.UUID{})
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" what is left?", root.ID)
	answer := a.Store.Jobs()[0].ReplyID
	later := a.Post(t, a.Bob, a.General, "and the notes", root.ID)
	if err := marks.MarkThreadRead(a.Ada, root.ID, later.ID); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	if err := a.Writing.WriteAnswer(a.As(a.Bot), answer, "Two reviews.", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	if unread(a.General, root.ID, later.ID) {
		t.Error("the reply posted while the answer was open came back unread")
	}
	if !unread(a.General, root.ID, answer) {
		t.Error("the answer in the thread that closed after the mark is read")
	}
}

// answerNews is chat at a clock the test moves (now), with the reading
// part that marks, and whether Ada has not read a message.
func answerNews(t *testing.T) (*assistants.Answers, *reading.Service, *time.Time, func(channelID, rootID, id uuid.UUID) bool) {
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	a := assistants.NewAnswers(t, chat.WithClock(func() time.Time { return now }))
	a.Accounts.Owners[a.Bot] = a.AdaID
	unread := func(channelID, rootID, id uuid.UUID) bool {
		t.Helper()
		u, err := a.Messages.Unread(t.Context(), a.AdaID, channelID, rootID, id)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	return a, reading.New(a.Service, a.Store), &now, unread
}
