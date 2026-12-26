// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package reading is what an answer reads before the model is called:
// the conversation as the assistant may read it, newest first within its
// budget (Material, Readable), the stored summary of what came before,
// extended when the conversation is over the budget (Compact), what a run
// remembers of the channel's record and the person's notes (Remembrance)
// and a woken run's frame. An observer's decision reads the same, without
// compacting; slash commands read their own way and share Budget and
// Remembrance.
package reading

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// ErrNoTrigger: the message that asked the assistant is not the last of
// the conversation it may read.
var ErrNoTrigger = errors.New("assistant: the message that asked is not in the conversation")

// contextShare is the part of a model's context window a call's
// conversation may fill: the rest is the system prompt, the tools, the
// rounds of tool use and the answer.
const contextShare = 4

// Reader reads, as the assistant, what an answer sends to the model.
type Reader struct {
	Chat     Conversations
	Accounts Accounts
	People   runs.Directory
	// Summaries keep the summaries of conversations over their budget;
	// summaries.NoSummaries keeps none (tests).
	Summaries summaries.Summaries
	// Memory is the channels' record and the owners' notes; nil remembers
	// nothing. Callers rebuild who asked, to read as them.
	Memory  Memory
	Callers runs.Callers
	// Writer writes a compaction's summary, with the answer's model and
	// key.
	Writer runs.Writer
	// Frames tell a person's time zone and the answer to a form that woke
	// a run (the tools' Kit); ActsLater says a run may act later, so its
	// frame tells the time.
	Frames    Frames
	ActsLater bool
	Limits    runs.Limits
	Now       func() time.Time
}

// Conversations read the conversation as the assistant (chat).
type Conversations interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	Members(ctx context.Context, channelID uuid.UUID) ([]chat.Member, error)
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	Messages(ctx context.Context, channelID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	Replies(ctx context.Context, rootID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	MessagesAfter(ctx context.Context, channelID, after uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	RepliesAfter(ctx context.Context, rootID, after uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	MessagesByID(ctx context.Context, ids []uuid.UUID) (views []chat.MessageView, unavailable []uuid.UUID, err error)
}

// Accounts name the assistant (identity).
type Accounts interface {
	AssistantAccount(ctx context.Context, id uuid.UUID) (identity.User, error)
}

// Memory is what a run remembers (the memory module).
type Memory interface {
	Remembered(ctx context.Context, channelID uuid.UUID) ([]memory.Entry, error)
	NotesFor(ctx context.Context, assistantID, ownerID uuid.UUID) ([]memory.Note, error)
}

// Frames tell what a woken run's frame names besides the job.
type Frames interface {
	TimeZoneOf(ctx context.Context, person uuid.UUID) string
	AnsweredFrame(ctx context.Context, j chat.AnswerJob) (*tools.FormAnswer, error)
}

// Budget is how many tokens of conversation a call of model may send: a
// share of its context window, capped by Limits.ContextTokens, which is
// all of it for a model of unknown window.
func Budget(c assistant.Catalog, l runs.Limits, provider, model string) int {
	limit := max(l.ContextTokens, 1)
	if m, ok := c.Model(provider, model); ok && m.ContextWindow > 0 {
		return min(m.ContextWindow/contextShare, limit)
	}
	return limit
}

// Roster is the directory as the conversation in channelID names it, with
// its members as the assistant reads them. Without them the run stops:
// whether a guest is among them (docs/explanation/guests.md) bounds whom it names and what
// it reaches.
func (rd *Reader) Roster(ctx context.Context, channelID uuid.UUID) (runs.Roster, error) {
	entries, err := rd.People.Directory(ctx)
	if err != nil {
		return runs.Roster{}, fmt.Errorf("directory: %w", err)
	}
	members, err := rd.Chat.Members(ctx, channelID)
	if err != nil {
		return runs.Roster{}, fmt.Errorf("members: %w", err)
	}
	return runs.RosterOf(entries, channelID).WithMembers(members), nil
}

// Readable reads the conversation the assistant may read, within limit
// tokens, and that holds text on the server: an encrypted one never goes
// to a model, checked here and not left to the text being empty. direct
// says it is a direct conversation, which billing pays differently.
func (rd *Reader) Readable(ctx context.Context, j chat.AnswerJob, limit int) (m Material, direct bool, err error) {
	c, err := rd.Chat.Channel(ctx, j.ChannelID)
	if err != nil {
		return Material{}, false, err
	}
	if c.Encrypted {
		return Material{}, false, chat.ErrEncrypted
	}
	if m, err = rd.Material(ctx, j, limit); err != nil {
		return Material{}, false, err
	}
	m.Remembered = rd.remembered(ctx, j, m.People, limit)
	// A task's channel takes at most half the budget again.
	m.frame, err = rd.framed(ctx, j, c, m.People, limit/2)
	return m, c.Kind == chat.KindDirect, err
}

// Parts is m as an answer's call sends it before the people part: the
// remembrance, the summary and the turns, and a woken run's frame.
func (m Material) Parts() []runs.Message {
	out := append(m.Remembered.Parts(), runs.MessagesOf(m.Summary.Text, m.Turns, true)...)
	if m.frame.Now != "" { // a woken run has its time too
		out = append(out, runs.Part(m.frame))
	}
	return out
}

// Foreign names what m holds that the person who asked did not write
// (docs/explanation/trust-rules.md): someone else's message, a service account's or a webhook's
// card, a relayed copy, a file someone else posted, a summary of a
// conversation that is not their direct one with the assistant, a record
// entry someone else asked for or confirmed, a task's channel, what a
// workflow's trigger or earlier step delivered to its step, or someone
// else's answer to a form. A run of such material is tainted from its
// first call, as after a tool result: what others wrote may steer it. The assistant's own answers, the
// person's own files and their notes are not foreign; a file's content
// reaches the model only as a tool result, which taints anyway. It reads
// m before compaction, so the lines a new summary folds were checked
// here.
func (m Material) Foreign(asker uuid.UUID) []string {
	ref := m.People.Ref(asker)
	var out []string
	other := func(lines []runs.Line) bool {
		return slices.ContainsFunc(lines, func(l runs.Line) bool { return !l.Own && l.Author != ref })
	}
	if other(m.Turns) {
		out = append(out, "conversation")
	}
	if m.Summary.Text != "" && m.Summary.PersonID != asker {
		out = append(out, "summary")
	}
	if m.Remembered.othersRecord {
		out = append(out, "record")
	}
	if other(m.frame.Channel) {
		out = append(out, "taskChannel")
	}
	if m.frame.Workflow != nil && len(m.frame.Workflow.Material) > 0 {
		out = append(out, "trigger")
	}
	if m.frame.Answered != nil && m.frame.Answered.ByID != asker.String() {
		out = append(out, "formAnswer")
	}
	return out
}

// Read is what the run read, as material its entries are checked against
// for foreign input (foreign.Find): the conversation's messages
// and a task's channel's by id, which the record reads again to see who
// wrote each, and a workflow step's values, which no person wrote here.
func (m Material) Read() []memory.Material {
	var out []memory.Material
	for _, l := range slices.Concat(m.Turns, m.frame.Channel) {
		out = append(out, memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: l.ID}})
	}
	if m.frame.Workflow != nil {
		for _, ref := range slices.Sorted(maps.Keys(m.frame.Workflow.Material)) {
			out = append(out, memory.Material{Origin: memory.Origin{Kind: memory.OriginTrigger}, Text: m.frame.Workflow.Material[ref]})
		}
	}
	return out
}

// Instructed is what a woken run was set to do (a task's or a
// follow-up's text) when the person set it or confirmed it in a card:
// only then is it their words (trust.Words); empty otherwise.
func (m Material) Instructed() string { return m.frame.instructed }
