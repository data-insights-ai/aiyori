// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// errNoCallers: a task reads a channel, and the reader cannot read as
// its owner.
var errNoCallers = errors.New("assistant: no callers to read a task's channel as its owner")

// frame is the last user part of a call besides the conversation: the
// time and the person's zone for a run that may act later, and what a
// woken run does: a follow-up's instruction, a task's or a workflow
// step's, and the channel the task or a person's workflow step reads as
// its owner. It changes every call, so it comes after the
// conversation's last cache breakpoint.
type frame struct {
	Now      string `json:"now,omitzero"`
	TimeZone string `json:"timeZone,omitzero"`
	FollowUp string `json:"followUp,omitzero"`
	// Answered is the answer to a form the assistant showed, for a run
	// that answer woke.
	Answered *tools.FormAnswer `json:"answered,omitzero"`
	Task     string            `json:"task,omitzero"`
	Channel  []runs.Line       `json:"channel,omitzero"`
	// EventRule is what an event rule of the channel tells the assistant to
	// do, and Event what happened: the message it matched, or the person
	// who joined.
	EventRule string     `json:"eventRule,omitzero"`
	Event     *ruleEvent `json:"event,omitzero"`
	// Workflow is what a workflow's step tells the assistant to do: the
	// instruction its owner wrote, and the material its references name.
	Workflow *workflowStep `json:"workflow,omitzero"`
	// instructed is the follow-up's or the task's text when the person
	// the run is for set or confirmed it (wakes.Wake.ConfirmedBy).
	instructed string
}

// workflowStep is a workflow's step: its instruction as written, with
// its references ({{trigger.text}}) left in, and their values by name as
// data, so nothing a trigger or an earlier step delivered instructs
// (docs/explanation/workflows.md, "Data between steps").
type workflowStep struct {
	Instruction string            `json:"instruction"`
	Material    map[string]string `json:"material,omitzero"`
}

// ruleEvent is what fired an event rule: a message by its id, or a
// person who joined by their ref.
type ruleEvent struct {
	Kind    string `json:"kind"`
	Message string `json:"message,omitzero"`
	Person  string `json:"person,omitzero"`
}

// framed is the frame of j; limit bounds a task's channel.
func (rd *Reader) framed(ctx context.Context, j chat.AnswerJob, limit int) (frame, error) {
	var f frame
	if rd.ActsLater || j.Wake != nil {
		f.Now, f.TimeZone = rd.Now().UTC().Format(time.RFC3339), rd.Frames.TimeZoneOf(ctx, j.RequestedBy)
	}
	switch {
	case j.Wake == nil:
	case j.Wake.Kind == wakes.WakeFollowUp:
		f.FollowUp = j.Wake.Instruction
		f.instructed = confirmed(j)
	case j.Wake.Kind == wakes.WakeMeeting: // the occasion says what to do
	case j.Wake.Kind == wakes.WakeEventRule:
		f.EventRule, f.Event = j.Wake.Instruction, eventOf(j)
	case j.Wake.Kind == wakes.WakeWorkflow:
		material, err := rd.workflowMaterial(ctx, j)
		if err != nil {
			return frame{}, err
		}
		f.Workflow = &workflowStep{Instruction: j.Wake.Instruction, Material: material}
		channel, err := rd.taskChannel(ctx, j, limit)
		if err != nil {
			return frame{}, err
		}
		f.Channel = channel
	case j.Wake.Kind == wakes.WakeAnswer:
		answer, err := rd.Frames.AnsweredFrame(ctx, j)
		if err != nil {
			return frame{}, err
		}
		f.FollowUp, f.Answered = tools.AnsweredFollowUp, answer
	default:
		f.Task = j.Wake.Instruction
		f.instructed = confirmed(j)
		channel, err := rd.taskChannel(ctx, j, limit)
		if err != nil {
			return frame{}, err
		}
		f.Channel = channel
	}
	return f, nil
}

// confirmed is j's instruction when the person it runs for set it or
// confirmed it as their own, empty when an assistant set it unasked.
func confirmed(j chat.AnswerJob) string {
	if j.Wake.ConfirmedBy == (uuid.UUID{}) || j.Wake.ConfirmedBy != j.RequestedBy {
		return ""
	}
	return j.Wake.Instruction
}

// eventOf is what fired the event rule of j.
func eventOf(j chat.AnswerJob) *ruleEvent {
	if j.Wake.Subject != (uuid.UUID{}) {
		return &ruleEvent{Kind: "newMember", Person: runs.RefOf(j.ChannelID, j.Wake.Subject)}
	}
	return &ruleEvent{Kind: "message", Message: j.MessageID.String()}
}

// taskChannel reads the newest messages of the channel a task or a
// person's workflow step reads (Wake.ScopeID) as its owner
// may read them now, within limit tokens; none when it reads no
// channel. An encrypted channel is never sent to a model (ADR 0006), and
// an owner who may no longer sign in or read it ends the run with
// noAccess.
func (rd *Reader) taskChannel(ctx context.Context, j chat.AnswerJob, limit int) ([]runs.Line, error) {
	if j.Wake.ScopeID == (uuid.UUID{}) {
		return nil, nil
	}
	if rd.Callers == nil {
		return nil, errNoCallers
	}
	owner, err := rd.Callers.PrincipalOf(ctx, j.RequestedBy, j.KeyID)
	if err == nil {
		owner, err = owner.Doing(identity.ScopeChatRead)
	}
	if err != nil {
		return nil, chat.ErrForbidden
	}
	asOwner := identity.WithPrincipal(ctx, owner)
	c, err := rd.Chat.Channel(asOwner, j.Wake.ScopeID)
	if err != nil {
		return nil, err
	}
	if c.Encrypted {
		return nil, chat.ErrEncrypted
	}
	page, err := rd.Chat.Messages(asOwner, c.ID, uuid.Max(), max(rd.Limits.ContextMessages, 1))
	if err != nil {
		return nil, err
	}
	people, err := rd.Roster(ctx, j.ChannelID)
	if err != nil {
		return nil, err
	}
	return runs.Bounded(runs.Transcript(runs.WithoutAnswers(page.Items), people, uuid.UUID{}), limit), nil
}
