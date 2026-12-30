// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"context"
	"uuid"
)

// DraftCommand names a draft revision among the commands' requests: it is
// in no menu, but runs as a personal command does (reviseDraft): private,
// paid by the personal side, kept as a command answer, and nothing posted.
const DraftCommand = "draft"

// DraftPreset is what a revision does with a draft, besides the person's
// own instruction.
type DraftPreset string

// The presets of a revision.
const (
	DraftImprove     DraftPreset = "improve"
	DraftFixSpelling DraftPreset = "fixSpelling"
	DraftShorter     DraftPreset = "shorter"
	DraftFormal      DraftPreset = "formal"
	DraftFriendly    DraftPreset = "friendly"
	DraftMarkdown    DraftPreset = "markdown"
	DraftTranslate   DraftPreset = "translate"
	// DraftReply writes the person's reply to the conversation, which it
	// always reads (DraftConversation), from the draft or none.
	DraftReply DraftPreset = "reply"
)

// DraftContext is what a revision reads besides the draft. Each names
// what the run reads before its call or the tools it is offered
// (commands.commandTools).
type DraftContext string

// DraftConversation: the newest messages of the thread or channel, as
// the caller reads them. With it an instruction or DraftReply may start
// from an empty draft: "answer Rene's question" writes the message.
const DraftConversation DraftContext = "conversation"

// DraftCalendar: the caller's calendars through their own connection, by
// the modules' tools of the group calendar (module.ToolGroupCalendar),
// which the revising assistant must be let use: their free and busy
// times, and their events once they let them be read. A revision with it
// may start from an empty draft, as "propose three slots" writes the
// message.
const DraftCalendar DraftContext = "calendar"

// DraftAsk is a revision as its caller asked it, kept with its answer
// (CommandRequest.Draft) until the work role reads it.
type DraftAsk struct {
	// Text is the draft; the work role clears it once its call is built.
	Text        string
	Preset      DraftPreset
	Language    string
	Instruction string
	Context     []DraftContext
	// Read says the work role read the ask and cleared its text; a job
	// that finds it so ran before.
	Read bool
}

// DraftRevisionRequest asks the caller's assistant to revise a draft for
// a channel, or a thread of it (ThreadRootID).
type DraftRevisionRequest struct {
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	// AssistantID is the assistant that revises; zero for the caller's
	// default (the one that answers their commands).
	AssistantID uuid.UUID
	Ask         DraftAsk
}

// DraftRevision is a started revision: the assistant that revises and
// the answer that streams, or the problem why there is none.
type DraftRevision struct {
	AssistantID uuid.UUID
	AnswerID    uuid.UUID
	Problem     string
}

// Reviser starts draft revisions; Commands does, in serve.
type Reviser interface {
	Revise(ctx context.Context, req DraftRevisionRequest) (DraftRevision, error)
}

// WithReviser lets the service start draft revisions through r.
func WithReviser(r Reviser) Option {
	return func(s *Service) { s.reviser = r }
}

// ReviseDraft starts a revision for the caller (Commands.Revise);
// ErrNotFound when the service has no reviser.
func (s *Service) ReviseDraft(ctx context.Context, req DraftRevisionRequest) (DraftRevision, error) {
	if s.reviser == nil {
		return DraftRevision{}, ErrNotFound
	}
	return s.reviser.Revise(ctx, req)
}
