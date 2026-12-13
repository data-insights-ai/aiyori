// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

// Material is what an answer reads: the assistant's name (Name) and the
// conversation, its stored summary (Summary) and the messages after it
// (Turns), which end with the message that asked; what the run
// remembers (Remembered) leads it and the people it names (People)
// follow it.
type Material struct {
	Name string
	key  summaries.SummaryKey
	// Summary is the summary to send; stored is the Through of the one
	// stored, which a new one extends (zero: none).
	Summary summaries.Summary
	stored  uuid.UUID
	Turns   []runs.Line
	// rooted says turns[0] is the thread's first message, which the
	// summary does not cover: it is sent whatever the budget, cut to half
	// of it.
	rooted bool
	// from is the oldest message the read reached; caughtUp says nothing
	// unread lies between the summary and it. A conversation without a
	// summary starts at what the read reached: older history stays out.
	from     uuid.UUID
	caughtUp bool
	// frame follows the conversation (frame.go).
	frame frame
	// Remembered leads the conversation (remembrance.go).
	Remembered Remembrance
	// open is the oldest answer still being written that the read met;
	// no summary covers it or what follows it.
	open uuid.UUID
	// People names the authors, mentions and owners by their refs.
	People runs.Roster
	self   uuid.UUID
}

// conversationOf is the conversation j belongs to: its thread, or the
// channel for a mention outside a thread and a direct conversation.
func conversationOf(j chat.AnswerJob) summaries.SummaryKey {
	k := summaries.SummaryKey{AssistantID: j.AssistantID, ChannelID: j.ChannelID}
	if j.ThreadRootID != j.MessageID {
		k.ThreadRootID = j.ThreadRootID
	}
	return k
}

// pageSize is how many messages one read of the conversation lists.
const pageSize = 200

// Material reads, as the assistant, the summary of j's conversation and
// the messages after it up to the one that asked, newest first, about
// tokens and at most Limits.ContextMessages of them, and a thread's first
// message unless the summary covers it, cut to half of tokens.
func (rd *Reader) Material(ctx context.Context, j chat.AnswerJob, tokens int) (Material, error) {
	account, err := rd.Accounts.AssistantAccount(ctx, j.AssistantID)
	if err != nil {
		return Material{}, err
	}
	m := Material{Name: account.DisplayName, key: conversationOf(j), self: j.AssistantID}
	if m.Summary, _, err = rd.Summaries.Summary(ctx, m.key); err != nil {
		return Material{}, fmt.Errorf("summary: %w", err)
	}
	if m.People, err = rd.Roster(ctx, j.ChannelID); err != nil {
		return Material{}, err
	}
	m.stored = m.Summary.Through
	messages, err := rd.conversation(ctx, j, &m, tokens)
	if err != nil {
		return Material{}, err
	}
	if messages, err = rd.withRoot(ctx, &m, messages); err != nil {
		return Material{}, err
	}
	m.Turns = runs.Transcript(messages, m.People, m.self)
	if m.rooted {
		m.Turns[0] = runs.CutTurn(m.Turns[0], tokens/2)
	}
	// The model answers that message or nothing: a conversation that does
	// not end with it (deleted, or emptied by an edit) is not sent.
	if j.Wake == nil && (len(m.Turns) == 0 || m.Turns[len(m.Turns)-1].ID != j.MessageID.String()) {
		return Material{}, ErrNoTrigger
	}
	return m, nil
}

// cost is what v costs in the model's context, nothing for a message no
// call sends (WithoutAnswers).
func (m *Material) cost(v chat.MessageView) int {
	sent := runs.WithoutAnswers([]chat.MessageView{v})
	if len(sent) == 0 {
		return 0
	}
	return runs.Tokens(runs.Transcript(sent, m.People, m.self)[0])
}

// list is a page of m's conversation: its thread's replies, or the
// channel's messages, before or after the cursor.
func (rd *Reader) list(ctx context.Context, m *Material, cursor uuid.UUID, after bool) (chat.Page[chat.MessageView], error) {
	switch {
	case m.key.ThreadRootID == (uuid.UUID{}) && after:
		return rd.Chat.MessagesAfter(ctx, m.key.ChannelID, cursor, pageSize)
	case m.key.ThreadRootID == (uuid.UUID{}):
		return rd.Chat.Messages(ctx, m.key.ChannelID, cursor, pageSize)
	case after:
		return rd.Chat.RepliesAfter(ctx, m.key.ThreadRootID, cursor, pageSize)
	}
	return rd.Chat.Replies(ctx, m.key.ThreadRootID, cursor, pageSize)
}

// conversation reads the messages of m's conversation up to the one that
// asked, newer than the summary, the newest first until they cost tokens
// or are Limits.ContextMessages, oldest first. It sets how far it read
// and the oldest answer still being written it met. Without a summary
// what it read is the conversation: nothing older is caught up on.
func (rd *Reader) conversation(ctx context.Context, j chat.AnswerJob, m *Material, tokens int) ([]chat.MessageView, error) {
	var out []chat.MessageView
	before, left, used := upTo(j), max(rd.Limits.ContextMessages, 1), 0
	m.caughtUp = m.Summary.Through == (uuid.UUID{})
	for {
		page, err := rd.list(ctx, m, before, false)
		if err != nil {
			return nil, err
		}
		for _, v := range page.Items {
			if v.ID.Compare(m.Summary.Through) <= 0 {
				m.caughtUp = true
				return runs.WithoutAnswers(out), nil
			}
			if left == 0 || used > tokens {
				return runs.WithoutAnswers(out), nil
			}
			if v.Answer.Open() {
				m.open = v.ID
			}
			out, left, used, m.from = append(out, v), left-1, used+m.cost(v), v.ID
		}
		if page.Next == (uuid.UUID{}) {
			m.caughtUp = true
			return runs.WithoutAnswers(out), nil
		}
		before = page.Next
	}
}

// withRoot puts a thread's first message before its replies unless the
// summary covers it, however far back the read went.
func (rd *Reader) withRoot(ctx context.Context, m *Material, replies []chat.MessageView) ([]chat.MessageView, error) {
	root := m.key.ThreadRootID
	if root == (uuid.UUID{}) || slices.Contains(m.Summary.Messages, root) {
		return replies, nil
	}
	v, err := rd.Chat.Message(ctx, root)
	if err != nil {
		return nil, err
	}
	with := runs.WithoutAnswers([]chat.MessageView{v})
	m.rooted = len(with) == 1
	return append(with, replies...), nil
}

// ahead reads, oldest first, the messages after the summary and before
// the oldest one the read reached, until they cost tokens or are
// Limits.ContextMessages (one alone is cut to tokens); last is the newest
// it read (a deleted one too), reached says it got to m.from. It stops
// before an answer still being written, which it may not skip.
func (rd *Reader) ahead(ctx context.Context, m *Material, tokens int) (chunk []runs.Line, last uuid.UUID, reached bool, err error) {
	var read []chat.MessageView
	used, left := 0, max(rd.Limits.ContextMessages, 1)
	last = m.Summary.Through
	done := func(reached bool) ([]runs.Line, uuid.UUID, bool, error) {
		chunk := runs.Transcript(runs.WithoutAnswers(read), m.People, m.self)
		if len(chunk) == 1 {
			chunk[0] = runs.CutTurn(chunk[0], tokens)
		}
		return chunk, last, reached, nil
	}
	for {
		page, err := rd.list(ctx, m, last, true)
		if err != nil {
			return nil, last, false, err
		}
		items := slices.SortedFunc(slices.Values(page.Items), func(x, y chat.MessageView) int { return x.ID.Compare(y.ID) })
		for _, v := range items {
			c := m.cost(v)
			switch {
			case v.ID.Compare(m.from) >= 0:
				return done(true)
			case v.Answer.Open() || (len(read) > 0 && (used+c > tokens || left == 0)):
				return done(false)
			}
			read, used, last = append(read, v), used+c, v.ID
			if c > 0 {
				left--
			}
		}
		if len(items) == 0 || page.Prev == (uuid.UUID{}) {
			return done(true)
		}
	}
}

// newest fits m's turns into budget with its summary: the thread's first
// message first when it is sent at all, then the newest that fit.
func newest(m Material, budget int) []runs.Line {
	budget -= runs.Estimated(m.Summary.Text)
	if !m.rooted {
		return runs.Bounded(m.Turns, budget)
	}
	root := m.Turns[0]
	return append([]runs.Line{root}, runs.Bounded(m.Turns[1:], budget-runs.Tokens(root))...)
}

// upTo is the cursor a read of j's conversation lists before: up to and
// with the message that asked, or, for a woken run, which no message
// asked, what was said before its answer.
func upTo(j chat.AnswerJob) uuid.UUID {
	if j.Wake != nil {
		return j.ReplyID
	}
	return runs.NextID(j.MessageID)
}
