// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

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
	// ChannelName, Channel and ChannelCut are the channel the task or a
	// person's workflow step reads (readChannel).
	ChannelName string      `json:"channelName,omitzero"`
	Channel     []runs.Line `json:"channel,omitzero"`
	ChannelCut  bool        `json:"channelCut,omitzero"`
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

// framed is the frame of j in the conversation here, which names people as
// it does; limit bounds a task's channel.
func (rd *Reader) framed(ctx context.Context, j chat.AnswerJob, here chat.ChannelView, people runs.Roster, limit int) (frame, error) {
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
		material, err := rd.workflowMaterial(ctx, j, here, people)
		if err != nil {
			return frame{}, err
		}
		f.Workflow = &workflowStep{Instruction: j.Wake.Instruction, Material: material}
		if err := rd.readChannel(ctx, j, &f, limit); err != nil {
			return frame{}, err
		}
	case j.Wake.Kind == wakes.WakeAnswer:
		answer, err := rd.Frames.AnsweredFrame(ctx, j)
		if err != nil {
			return frame{}, err
		}
		f.FollowUp, f.Answered = tools.AnsweredFollowUp, answer
	default:
		f.Task = j.Wake.Instruction
		f.instructed = confirmed(j)
		if err := rd.readChannel(ctx, j, &f, limit); err != nil {
			return frame{}, err
		}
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
