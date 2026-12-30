// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package schema

import (
	"encoding/json/v2"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// Message is a message row as chat's type.
func Message(m gen.ChatMessage) chat.Message {
	out := chat.Message{
		ID: m.ID, Seq: m.Seq.Int64, ChannelID: m.ChannelID, AuthorID: m.AuthorID, CreatedAt: m.CreatedAt, EditedAt: m.EditedAt, DeletedAt: m.DeletedAt,
		AlsoInChannel: m.AlsoInChannel, Answer: answer(m), AgentDepth: int(m.AgentDepth), Imported: m.Imported,
		System: FromJSON[chat.System](m.System), Persona: FromJSON[chat.Persona](m.Persona), Cards: Cards(m.Cards),
		Automation: FromJSON[chat.Automation](m.Automation), Command: FromJSON[chat.Command](m.Command),
		NoPreviews: m.NoPreviews,
	}
	if m.Priority != nil {
		out.Priority.Level = chat.PriorityLevel(*m.Priority)
	}
	out.Priority.RequestAck = m.RequestAck
	if m.ReadGrant != nil {
		out.ReadGrant = chat.Grant{Reach: chat.Reach(*m.ReadGrant), Documents: m.ReadGrantDocuments.Bool}
	}
	if m.ThreadRootID != nil {
		out.ThreadRootID = *m.ThreadRootID
	}
	if m.QuoteAuthorID != nil && m.QuoteCreatedAt != nil {
		out.Quote = chat.Quote{AuthorID: *m.QuoteAuthorID, CreatedAt: *m.QuoteCreatedAt}
		if m.QuoteOf != nil {
			out.Quote.MessageID = *m.QuoteOf
		}
	}
	if m.OriginID != nil && m.OriginAuthorName != nil {
		out.Origin = chat.Origin{ID: *m.OriginID, AuthorName: *m.OriginAuthorName}
		if m.OriginChangedAt != nil {
			out.Origin.ChangedAt = *m.OriginChangedAt
		}
		if m.OriginAuthorID != nil {
			out.Origin.AuthorID = *m.OriginAuthorID
		}
	}
	return out
}

// Messages are message rows as chat's type.
func Messages(rows []gen.ChatMessage) []chat.Message {
	out := make([]chat.Message, len(rows))
	for i, r := range rows {
		out[i] = Message(r)
	}
	return out
}

// Version is a version row as chat's type.
func Version(v gen.ChatMessageVersion) chat.Version {
	return chat.Version{MessageID: v.MessageID, Number: int(v.Version), Markdown: v.Markdown, CreatedAt: v.CreatedAt}
}

// answer is the answer a message row carries.
func answer(m gen.ChatMessage) chat.Answer {
	a := chat.Answer{
		State: chat.AnswerState(maybe.Value(m.AnswerState)), Problem: chat.AnswerProblem(maybe.Value(m.AnswerProblem)),
		WaitingFor: chat.Waiting(maybe.Value(m.AnswerWaitingFor)), Place: int(m.AnswerPlace.Int32),
	}
	if m.AnswerFor != nil {
		a.For = *m.AnswerFor
	}
	if m.AnswerTo != nil {
		a.To = *m.AnswerTo
	}
	if m.AnswerEventRule != nil {
		a.EventRule = *m.AnswerEventRule
	}
	if m.AnswerWorkflowRun != nil {
		a.WorkflowRun = *m.AnswerWorkflowRun
	}
	if m.AnswerHeldFor != nil {
		a.HeldFor = *m.AnswerHeldFor
	}
	if m.AnswerStoppedBy != nil {
		a.StoppedBy = *m.AnswerStoppedBy
	}
	if m.AnswerClosedAt != nil {
		a.ClosedAt = *m.AnswerClosedAt
	}
	// Steps are the work role's writing, bounded by the column's check;
	// ones that do not parse show none.
	_ = json.Unmarshal(m.AnswerSteps, &a.Steps)
	return a
}

// FromJSON reads an object column (a system message's record, a
// persona); nil when it is NULL. The columns' checks keep them objects.
func FromJSON[T any](raw []byte) *T {
	if raw == nil {
		return nil
	}
	var v T
	if json.Unmarshal(raw, &v) != nil {
		return new(v)
	}
	return &v
}

// Cards reads a message's cards; nil when the column is NULL.
func Cards(raw []byte) []rich.Card {
	if raw == nil {
		return nil
	}
	var cards []rich.Card
	if json.Unmarshal(raw, &cards) != nil {
		return nil
	}
	return cards
}
