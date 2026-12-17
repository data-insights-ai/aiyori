// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

// answersCases are what an answers.Store holds of assistants' answers.
var answersCases = cases{
	{"an answer's state, hold, steps and stop are stored", answerStates},
	{"an answer is read when marked after it closed", readAnswers},
	{"only a waiting answer takes a place; the first version is written anew", placesAndText},
	{"open answers are listed oldest first; one answers in a channel for a member", openAnswers},
	{"jobs are enqueued only inside a transaction", jobsInTx},
	{"a reply keeps the grant of its call without membership", readGrants},
}

func readGrants(t *testing.T, s Store) {
	ctx, ada, agent := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	asked := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	for i, want := range []chat.Grant{{}, {Reach: chat.ReachIDs}, {Reach: chat.ReachThread, Documents: true}} {
		m := chat.Message{ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: agent, CreatedAt: at(3 + i), ThreadRootID: asked.ID, ReadGrant: want}
		if err := s.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		if got := must(s.MessageByID(ctx, m.ID))(t).ReadGrant; got != want {
			t.Errorf("stored %+v, read %+v", want, got)
		}
	}
}

// answer stores an open answer of bot to question, for whom, at minute.
func answer(t *testing.T, s Store, question chat.Message, bot, forID uuid.UUID, state chat.AnswerState, minute int) chat.Message {
	t.Helper()
	m := chat.Message{
		ID: uuid.NewV7(), ChannelID: question.ChannelID, AuthorID: bot, CreatedAt: at(minute),
		Answer: chat.Answer{State: state, For: forID, To: question.ID},
	}
	if err := s.InsertMessage(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

func answerStates(t *testing.T, s Store) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	a := answer(t, s, post(t, s, c.ID, ada, uuid.UUID{}, 2), bot, ada, chat.AnswerQueued, 3)
	read := func() chat.Answer { t.Helper(); return inUTC(must(s.MessageByID(ctx, a.ID))(t)).Answer }
	waiting := chat.Answer{State: chat.AnswerWaiting, WaitingFor: chat.WaitingSandbox, Place: 2, For: uuid.NewV7()}
	if err := s.SetAnswer(ctx, a.ID, waiting); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.State != chat.AnswerWaiting || got.WaitingFor != chat.WaitingSandbox || got.Place != 2 || got.For != ada || !got.ClosedAt.IsZero() {
		t.Errorf("waiting, still for ada: %+v", got)
	}
	if err := s.HoldAnswer(ctx, a.ID, ada); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.HeldFor != ada {
		t.Errorf("held: %+v", got)
	}
	if err := s.HoldAnswer(ctx, a.ID, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	steps := []chat.AnswerStep{{At: at(4), Text: "Reading"}, {At: at(5), Tool: "search", Rule: uuid.NewV7(), To: "https://example.org"}}
	if err := s.SetAnswerSteps(ctx, a.ID, steps); err != nil {
		t.Fatal(err)
	}
	got := read()
	if got.HeldFor != (uuid.UUID{}) || len(got.Steps) != 2 ||
		got.Steps[1].Tool != "search" || got.Steps[1].Rule != steps[1].Rule || !got.Steps[0].At.Equal(at(4)) {
		t.Errorf("hold ended, steps stored: %+v", got)
	}
	if err := s.SetAnswer(ctx, a.ID, chat.Answer{State: chat.AnswerDone, ClosedAt: at(6)}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.State != chat.AnswerDone || got.WaitingFor != "" || got.Place != 0 || !got.ClosedAt.Equal(at(6)) {
		t.Errorf("done: %+v", got)
	}
	stopper := uuid.NewV7()
	if err := s.StopAnswer(ctx, a.ID, chat.ProblemDisabled, stopper, at(7)); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.State != chat.AnswerFailed || got.Problem != chat.ProblemDisabled || got.StoppedBy != stopper || !got.ClosedAt.Equal(at(7)) {
		t.Errorf("stopped: %+v", got)
	}
}

func readAnswers(t *testing.T, s Store) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	join(t, s, c.ID, bot, chat.RoleMember, 1)
	a := answer(t, s, post(t, s, c.ID, ada, uuid.UUID{}, 2), bot, ada, chat.AnswerWriting, 3)
	if err := s.SetAnswer(ctx, a.ID, chat.Answer{State: chat.AnswerDone, ClosedAt: at(6)}); err != nil {
		t.Fatal(err)
	}
	later := post(t, s, c.ID, bot, uuid.UUID{}, 4)
	if err := s.MarkRead(ctx, c.ID, ada, later.ID, at(5)); err != nil {
		t.Fatal(err)
	}
	readOf := func(id uuid.UUID) bool {
		t.Helper()
		return must(s.ReadStates(ctx, c.ID, uuid.UUID{}, id, []uuid.UUID{ada}))(t)[ada]
	}
	if readOf(a.ID) || !readOf(later.ID) {
		t.Error("marked before the answer closed: the answer is unread, the plain message read")
	}
	last := post(t, s, c.ID, bot, uuid.UUID{}, 7)
	if err := s.MarkRead(ctx, c.ID, ada, last.ID, at(7)); err != nil {
		t.Fatal(err)
	}
	if !readOf(a.ID) {
		t.Error("an answer marked after it closed is unread")
	}
}

func placesAndText(t *testing.T, s Store) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	q := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	a := answer(t, s, q, bot, ada, chat.AnswerWriting, 3)
	if placed, err := s.PlaceAnswer(ctx, a.ID, 3); err != nil || placed {
		t.Errorf("placed while writing: %v, %v", placed, err)
	}
	if err := s.SetAnswer(ctx, a.ID, chat.Answer{State: chat.AnswerWaiting, WaitingFor: chat.WaitingSandbox, Place: 5}); err != nil {
		t.Fatal(err)
	}
	if placed, err := s.PlaceAnswer(ctx, a.ID, 3); err != nil || !placed {
		t.Errorf("placed while waiting for the sandbox: %v, %v", placed, err)
	}
	if got := must(s.MessageByID(ctx, a.ID))(t).Answer.Place; got != 3 {
		t.Errorf("place: %d", got)
	}
	for _, text := range []string{"Hel", "Hello"} {
		if err := s.PutFirstVersion(ctx, chat.Version{MessageID: a.ID, Number: 1, Markdown: text, CreatedAt: at(4)}); err != nil {
			t.Fatal(err)
		}
	}
	if vs := must(s.VersionsOfMessage(ctx, a.ID))(t); len(vs) != 1 || vs[0].Markdown != "Hello" || vs[0].Number != 1 {
		t.Errorf("the first version, written anew: %+v", vs)
	}
}

func openAnswers(t *testing.T, s Store) {
	ctx, ada, bob, bot := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindDirect, "ada:bob", ada, 1)
	join(t, s, c.ID, bob, chat.RoleMember, 1)
	q := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	queued, writing := answer(t, s, q, bot, ada, chat.AnswerQueued, 3), answer(t, s, post(t, s, c.ID, ada, uuid.UUID{}, 2), bot, ada, chat.AnswerWriting, 4)
	answer(t, s, post(t, s, c.ID, ada, uuid.UUID{}, 2), bot, ada, chat.AnswerDone, 5)
	gone := answer(t, s, post(t, s, c.ID, ada, uuid.UUID{}, 2), bot, ada, chat.AnswerQueued, 5)
	answer(t, s, post(t, s, c.ID, ada, uuid.UUID{}, 2), bot, ada, chat.AnswerQueued, 9)
	if err := s.MarkDeleted(ctx, gone.ID, at(6)); err != nil {
		t.Fatal(err)
	}
	got, err := s.OpenAnswersBefore(ctx, at(8), 10)
	want := []answers.OpenAnswer{{ReplyID: queued.ID, AssistantID: bot}, {ReplyID: writing.ID, AssistantID: bot}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("open before minute 8: %+v, %v", got, err)
	}
	if got := must(s.OpenAnswersBefore(ctx, at(8), 1))(t); len(got) != 1 || got[0].ReplyID != queued.ID {
		t.Errorf("the oldest one: %+v", got)
	}
}

func jobsInTx(t *testing.T, s Store) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	m := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	answerJob := chat.AnswerJob{ReplyID: uuid.NewV7(), MessageID: m.ID, ChannelID: c.ID, AssistantID: bot, RequestedBy: ada}
	observeJob := chat.ObserveJob{DecisionID: uuid.NewV7(), MessageID: m.ID, ChannelID: c.ID, AssistantID: bot, AuthorID: ada}
	stopJob := answers.StopJob{ReplyID: uuid.NewV7(), AssistantID: bot}
	enqueue := []func(context.Context, Store) error{
		func(ctx context.Context, s Store) error { return s.EnqueueAnswer(ctx, answerJob) },
		func(ctx context.Context, s Store) error { return s.EnqueueObserve(ctx, observeJob) },
		func(ctx context.Context, s Store) error { return s.EnqueueStop(ctx, stopJob) },
	}
	for i, e := range enqueue {
		if err := e(ctx, s); err == nil {
			t.Errorf("job %d enqueued outside a transaction", i)
		}
	}
	err := s.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		for _, e := range enqueue {
			if err := e(ctx, tx.(Store)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Errorf("enqueued inside: %v", err)
	}
}

// readBoundFiles: an invocation's bounds keep only the files of messages
// its grant reads, in the query, for each kind of bound.
func readBoundFiles(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPrivate, "bounded", ada, 1)
	root, alone := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2)
	reply, late := post(t, s, c.ID, ada, root.ID, 3), post(t, s, c.ID, ada, root.ID, 3)
	of := map[uuid.UUID]uuid.UUID{}
	for i, m := range []chat.Message{root, alone, reply, late} {
		f := upload(t, s, c.ID, ada, string(rune('a'+i))+".txt", "text/plain", 1, 4)
		attach(t, s, f, m.ID)
		of[m.ID] = f.ID
	}
	filesOf := func(ids ...uuid.UUID) []uuid.UUID {
		out := make([]uuid.UUID, len(ids))
		for i, id := range ids {
			out[i] = of[id]
		}
		return out
	}
	for name, b := range map[string]struct {
		within chat.ReadBounds
		want   []uuid.UUID
	}{
		"none":           {chat.ReadBounds{}, nil},
		"one message":    {chat.ReadBounds{Messages: []uuid.UUID{alone.ID}}, filesOf(alone.ID)},
		"up to a reply":  {chat.ReadBounds{UpTo: reply.ID}, filesOf(root.ID, alone.ID, reply.ID)},
		"a thread to it": {chat.ReadBounds{Threads: []chat.ThreadBound{{Root: root.ID, UpTo: reply.ID}}}, filesOf(root.ID, reply.ID)},
	} {
		got := attachmentIDs(must(s.FilesOfChannel(ctx, c.ID, files.FileListing{Sort: files.SortByName, Limit: 10, Within: &b.within}))(t))
		if !slices.Equal(got, b.want) {
			t.Errorf("%s: %v, want %v", name, got, b.want)
		}
	}
}
