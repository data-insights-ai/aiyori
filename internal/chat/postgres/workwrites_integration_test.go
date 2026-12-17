// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// The work role writes only assistants' answers: a long job's reply beside
// an open, unheld answer of its assistant for the same person, the text
// of an open answer; never a person's message,
// another assistant's reply where it answers nobody, a closed answer
// opened again, or a person's text.
func TestTheWorkRoleWritesOnlyAnswers(t *testing.T) {
	n, post := newNewsCheck(t)
	ctx, at := t.Context(), time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	bot := uuid.NewV7()
	said := post(uuid.UUID{})
	open := chat.Message{ID: uuid.NewV7(), ChannelID: n.channelID, AuthorID: bot, CreatedAt: at, ThreadRootID: said,
		Answer: chat.Answer{State: chat.AnswerWriting, For: n.reader, To: said}}
	if err := n.store.InsertMessage(ctx, open); err != nil {
		t.Fatal(err)
	}
	job := chat.Message{ID: uuid.NewV7(), ChannelID: n.channelID, AuthorID: bot, CreatedAt: at, ThreadRootID: said,
		Answer: chat.Answer{State: chat.AnswerWriting, For: n.reader}}
	if err := n.work.InsertMessage(ctx, job); err != nil {
		t.Errorf("a long job's reply: %v", err)
	}
	forged := []chat.Message{
		{ID: uuid.NewV7(), ChannelID: n.channelID, AuthorID: n.reader, CreatedAt: at},
		{ID: uuid.NewV7(), ChannelID: n.channelID, AuthorID: uuid.NewV7(), CreatedAt: at, Answer: chat.Answer{State: chat.AnswerWriting, For: n.reader}},
		{
			ID: uuid.NewV7(), ChannelID: n.channelID, AuthorID: bot, CreatedAt: at, ThreadRootID: said, AlsoInChannel: true,
			Answer: chat.Answer{State: chat.AnswerWriting, For: n.reader},
		},
		// A long job's reply claiming what a call read: only the call's
		// opening in the api names that (its "read: …" line).
		{
			ID: uuid.NewV7(), ChannelID: n.channelID, AuthorID: bot, CreatedAt: at, ThreadRootID: said,
			Answer: chat.Answer{State: chat.AnswerWriting, For: n.reader}, ReadGrant: chat.Grant{Reach: chat.ReachMessage},
		},
	}
	for i, m := range forged {
		if err := n.work.InsertMessage(ctx, m); err == nil {
			t.Errorf("forged message %d inserted", i)
		}
	}
	if err := n.work.PutFirstVersion(ctx, chat.Version{MessageID: said, Number: 2, Markdown: "I quit.", CreatedAt: at}); err == nil {
		t.Error("the work role wrote a person's text")
	}
	if err := n.work.SetAnswer(ctx, said, chat.Answer{State: chat.AnswerWriting}); err == nil {
		t.Error("the work role made a person's message an answer")
	}
	if err := n.work.PutFirstVersion(ctx, chat.Version{MessageID: open.ID, Number: 1, Markdown: "On it.", CreatedAt: at}); err != nil {
		t.Errorf("an open answer's text: %v", err)
	}
	if err := n.work.SetAnswer(ctx, open.ID, chat.Answer{State: chat.AnswerDone, ClosedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := n.work.SetAnswer(ctx, open.ID, chat.Answer{State: chat.AnswerWriting}); err == nil {
		t.Error("the work role opened a closed answer again")
	}
	if err := n.work.PutFirstVersion(ctx, chat.Version{MessageID: open.ID, Number: 2, Markdown: "Changed.", CreatedAt: at}); err == nil {
		t.Error("the work role changed a closed answer's text")
	}
}

// An answer held for the person who asked takes no step from the work
// role, and anchors no long job's reply.
func TestTheWorkRoleAddsNothingBesideAHeldAnswer(t *testing.T) {
	n, post := newNewsCheck(t)
	ctx, at := t.Context(), time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	said := post(uuid.UUID{})
	held := chat.Message{ID: uuid.NewV7(), ChannelID: n.channelID, AuthorID: uuid.NewV7(), CreatedAt: at, ThreadRootID: said,
		Answer: chat.Answer{State: chat.AnswerWriting, For: n.reader, To: said}}
	if err := n.store.InsertMessage(ctx, held); err != nil {
		t.Fatal(err)
	}
	if err := n.store.HoldAnswer(ctx, held.ID, n.reader); err != nil {
		t.Fatal(err)
	}
	if err := n.work.SetAnswerSteps(ctx, held.ID, []chat.AnswerStep{{At: at, Text: "Grace wrote: 40 seats"}}); err == nil {
		t.Error("the work role added a step to a held answer")
	}
	beside := chat.Message{ID: uuid.NewV7(), ChannelID: n.channelID, AuthorID: held.AuthorID, CreatedAt: at, ThreadRootID: said,
		Answer: chat.Answer{State: chat.AnswerWriting, For: n.reader}}
	if err := n.work.InsertMessage(ctx, beside); err == nil {
		t.Error("a long job's reply beside a held answer")
	}
}
