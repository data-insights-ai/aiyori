// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package notices is what chat asks notify to tell, in the transaction
// of the change it is news of: a new message, a new mention, an answer's
// state. Its functions take the transaction and open none.
package notices

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// SourceAssistant is the notification of an assistant's answer that
// waits for the person it is for or failed (notify.Request.Answer); the
// inbox gathers it.
const SourceAssistant notify.Source = "assistant"

// assistantLine is what a push of an assistant's answer says.
var assistantLine = notify.Line{
	"en": "Your assistant needs your attention",
	"de": "Ihr Assistent braucht Ihre Aufmerksamkeit",
	"es": "Su asistente necesita su atención",
}

// Posted asks notify, in the posting transaction, to tell people of
// a new message: the people it mentions (each in a request of their own,
// Mentioned), and in one request the other members of a direct
// conversation, the people in a thread of a reply, and members whose
// keywords the text holds, but not the mentioned. notify tells each once
// and decides whether it alerts (internal/notify/README.md). Each carries
// the message's priority. A mention of the whole channel
// (<@channel>, <@here>) is no notification: it would be one row per
// member, while the mention count and the message's own event tell every
// member of it at the cost of one row (mentions.Set).
func Posted(ctx context.Context, tx chat.Store, c chat.Channel, m chat.Message, mentioned []uuid.UUID) error {
	r := notify.NewRequest()
	r.ChannelID, r.MessageID, r.ThreadRootID, r.ActorID, r.Keywords = c.ID, m.ID, m.ThreadRootID, m.AuthorID, true
	r.Priority = notify.Priority(m.Priority.Level)
	r.Skip = mentioned
	if err := Mentioned(ctx, tx, m, mentioned); err != nil {
		return err
	}
	if c.Kind == chat.KindDirect {
		members, err := tx.MembersOfChannel(ctx, c.ID)
		if err != nil {
			return err
		}
		for _, member := range members {
			r.Recipients = append(r.Recipients, notify.Recipient{UserID: member.UserID, Source: notify.SourceDirect})
		}
	}
	if m.Reply() {
		people, err := tx.ThreadParticipants(ctx, m.ThreadRootID)
		if err != nil {
			return err
		}
		r.Recipients = append(r.Recipients, recipients(people, notify.SourceThreadReply)...)
	}
	return tx.Notify(ctx, r)
}

// Mentioned asks notify to tell the people a post mentions, or an
// edit mentions newly. Each request has an id derived from the message and
// the person, so mentioning them again (removed by one edit, added back
// by the next) tells them no second time. An answer's mention is news from
// the answer's close (Request.NewsAt).
func Mentioned(ctx context.Context, tx chat.Store, m chat.Message, added []uuid.UUID) error {
	for _, id := range added {
		r := about(m, "mention", id)
		r.Priority = notify.Priority(m.Priority.Level)
		r.Recipients = recipients([]uuid.UUID{id}, notify.SourceMention)
		if err := tx.Notify(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

// MentionedWithin is Mentioned for people whom by mentioned at a later time
// in what a module keeps by the message, a document: it is news from then,
// for those who read the message long ago, too.
func MentionedWithin(ctx context.Context, tx chat.Store, m chat.Message, by uuid.UUID, at time.Time, added []uuid.UUID) error {
	for _, id := range added {
		r := about(m, "mention", id)
		r.ActorID, r.NewsAt = by, at
		r.Recipients = recipients([]uuid.UUID{id}, notify.SourceMention)
		if err := tx.Notify(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

// AnswerChanged tells people of an answer's new state in the transaction
// that writes it. An answer that leaves waiting ends its waiting
// notification (a Gone for the reply: nothing else is about it yet); one
// that starts waiting tells the person it is for, as news of an assistant
// that waits for them; a closed one is Answered, but not to the people
// told, whom its mentions told already.
func AnswerChanged(ctx context.Context, tx chat.Store, reply chat.Message, state chat.AnswerState, told []uuid.UUID) error {
	if reply.Answer.State == chat.AnswerWaiting && state != chat.AnswerWaiting {
		if err := tx.Notify(ctx, notify.Gone{MessageID: reply.ID, ChannelID: reply.ChannelID}); err != nil {
			return err
		}
	}
	switch {
	case state == chat.AnswerWaiting && reply.Answer.State != chat.AnswerWaiting && reply.Answer.For != (uuid.UUID{}):
		// Each wait is news of its own: a second confirmation of the same
		// answer tells the person again.
		r := notify.NewRequest()
		r.ChannelID, r.MessageID, r.ThreadRootID, r.ActorID = reply.ChannelID, reply.ID, reply.ThreadRootID, reply.AuthorID
		r.Recipients, r.Answer, r.Line = recipients([]uuid.UUID{reply.Answer.For}, SourceAssistant), notify.AnswerWaiting, assistantLine
		return tx.Notify(ctx, r)
	case (chat.Answer{State: state}).Open():
		return nil
	}
	return Answered(ctx, tx, reply, state, told)
}

// Answered asks notify, in the transaction that closes an
// assistant's answer, to tell people it is there. A done answer tells the
// person it is for and the thread's participants, as a reply in the
// thread, or as a direct message for an answer in a direct conversation
// itself. A failed one tells only the person it is for, as news of an
// assistant (SourceAssistant), which the inbox gathers. Each request has an
// id derived from the reply and the person, so an answer tells nobody
// twice; notify keeps people only (Conversations.Reachable), so the
// assistant itself and other assistants in the thread get nothing. Nor do
// the people told, whom the answer mentions and Mentioned tells.
func Answered(ctx context.Context, tx chat.Store, reply chat.Message, state chat.AnswerState, told []uuid.UUID) error {
	var people []uuid.UUID
	if reply.Answer.For != (uuid.UUID{}) {
		people = append(people, reply.Answer.For)
	}
	// A failed answer is the asker's alone. A done one in a direct
	// conversation itself (docs/explanation/assistants.md#who-pays) tells the person as a direct message;
	// one in a thread tells the thread.
	var source notify.Source
	switch {
	case state == chat.AnswerFailed:
		source = SourceAssistant
	case reply.ThreadRootID == (uuid.UUID{}):
		source = notify.SourceDirect
	default:
		source = notify.SourceThreadReply
		participants, err := tx.ThreadParticipants(ctx, reply.ThreadRootID)
		if err != nil {
			return err
		}
		people = append(people, participants...)
	}
	for i, id := range people {
		if id == reply.AuthorID || slices.Index(people, id) < i || slices.Contains(told, id) {
			continue // the assistant itself, or told already: here or as mentioned
		}
		r := about(reply, "answered", id)
		r.Recipients = recipients([]uuid.UUID{id}, source)
		if source == SourceAssistant {
			r.Answer, r.Line = notify.AnswerFailed, assistantLine
		}
		if err := tx.Notify(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

// about is the request that tells person of m, with an id derived from m,
// what it tells and the person, so it is told once; news from an answer's
// close.
func about(m chat.Message, what string, person uuid.UUID) notify.Request {
	return notify.Request{
		ID: notify.DerivedID(m.ID, what, person), ChannelID: m.ChannelID, MessageID: m.ID, ThreadRootID: m.ThreadRootID,
		ActorID: m.AuthorID, NewsAt: m.Answer.ClosedAt,
	}
}

func recipients(ids []uuid.UUID, source notify.Source) []notify.Recipient {
	out := make([]notify.Recipient, len(ids))
	for i, id := range ids {
		out[i] = notify.Recipient{UserID: id, Source: source}
	}
	return out
}
