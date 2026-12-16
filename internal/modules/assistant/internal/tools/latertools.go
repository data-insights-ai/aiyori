// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/v2"
	"errors"
	"maps"
	"strings"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

// Reminders is how an assistant reminds the person who asked it; the
// reminders module's *reminders.Service is one.
type Reminders interface {
	RemindFor(ctx context.Context, person, keyID uuid.UUID, in reminders.NewReminder) (reminders.Reminder, error)
}

// Later is what an assistant sets itself for later; *tasks.Service is one.
// Each acts as the calling assistant; the person and the place come from
// the run, never from the model.
type Later interface {
	FollowUp(ctx context.Context, in tasks.NewFollowUp) (tasks.AssistantTask, error)
	Recurring(ctx context.Context, in tasks.NewRecurring) (tasks.AssistantTask, error)
	FollowLongJob(ctx context.Context, in tasks.NewLongJob) (tasks.AssistantTask, error)
	// EndLongJob removes a long job its queue never took.
	EndLongJob(ctx context.Context, id uuid.UUID) error
}

// The tools that act later.
const (
	createReminderTool   = "create_reminder"
	scheduleFollowUpTool = "schedule_followup"
	scheduleTaskTool     = "schedule_task"
)

// laterRules tell the model about time when it may act later.
const laterRules = `

You may act later: create_reminder reminds the person who asked you, ` +
	`schedule_followup makes you run again in this thread with an instruction you write, and, ` +
	`for your owner in your direct conversation, schedule_task runs you on a schedule. ` +
	`Times are RFC 3339 with an offset; "now" and the person's "timeZone" are in the user turn. ` +
	`A time must be after now and within a year.`

// refusal is a tool's error the model may read as it is: the schedule
// module's words name a field or a bound, never stored data.
type refusal struct{ text string }

func (r refusal) Error() string { return r.text }

// laterInput is what the tools that act later take.
type laterInput struct {
	Text        string `json:"text,omitempty"`
	At          string `json:"at"`
	Message     string `json:"message,omitempty"`
	Instruction string `json:"instruction,omitempty"`
	Repeat      string `json:"repeat,omitempty"`
	Channel     string `json:"channel,omitempty"`
	TimeZone    string `json:"timeZone,omitempty"`
}

// laterTools are the tools of j's run that act later: a reminder for the
// person who asked and a follow-up in this thread for every run a person
// asked; a recurring task only in a person's own run with their own
// assistant (owned says so). A run woken by the schedule sets no
// recurring task. Setting a recurring task always asks the person, as does a follow-up
// outside a direct conversation, where others read along.
func (a *Kit) laterTools(j chat.AnswerJob, owned bool) map[string]Tool {
	if a.Later == nil || a.Reminders == nil {
		return nil
	}
	var followUps atomic.Int32
	prepare := func(ctx context.Context, c *runs.ToolCall) (ToolArgs, error) { return a.prepareLater(ctx, j, c) }
	out := map[string]Tool{
		createReminderTool: {
			Spec: runs.ToolSpec{
				Name: createReminderTool,
				Description: "Remind the person who asked you at a time: " +
					"of a message of this conversation, of a text, or both. " +
					"The reminder is theirs; they see, snooze or delete it.",
				Schema: ObjectSchema(map[string]any{
					"at":      map[string]any{"type": "string", "format": "date-time", "description": "When, RFC 3339 with offset"},
					"text":    map[string]any{"type": "string", "maxLength": 1000, "description": "What to remind them of"},
					"message": map[string]any{"type": "string", "description": "A message's id of this conversation to remind them of"},
				}, "at"),
			},
			Writes: true, Needs: identity.ScopeScheduleWrite, Prepare: prepare,
			Run: func(ctx context.Context, p ToolArgs) (ToolOutput, error) { return a.createReminder(ctx, j, p) },
		},
		scheduleFollowUpTool: {
			Spec: runs.ToolSpec{
				Name:        scheduleFollowUpTool,
				Description: "Run again in this thread at a time, with an instruction for yourself, as if mentioned here then, with the access you have then.",
				Schema: ObjectSchema(map[string]any{
					"at":          map[string]any{"type": "string", "format": "date-time", "description": "When, RFC 3339 with offset"},
					"instruction": map[string]any{"type": "string", "minLength": 1, "maxLength": 2000, "description": "What to do then"},
				}, "at", "instruction"),
			},
			Writes: true, Needs: identity.ScopeAssistantWrite, Confirm: j.Asked != chat.AskedByDirect, Prepare: prepare,
			Run: func(ctx context.Context, p ToolArgs) (ToolOutput, error) {
				return a.scheduleFollowUp(ctx, j, p, &followUps)
			},
		},
	}
	if owned && j.Wake == nil {
		out[scheduleTaskTool] = Tool{
			Spec: runs.ToolSpec{
				Name: scheduleTaskTool,
				Description: "Run on a schedule for your owner, with their permissions, answering them here: " +
					"daily, on weekdays or weekly at the time of day of the first run.",
				Schema: ObjectSchema(map[string]any{
					"at":          map[string]any{"type": "string", "format": "date-time", "description": "The first run, RFC 3339 with offset"},
					"instruction": map[string]any{"type": "string", "minLength": 1, "maxLength": 2000, "description": "What to do each time"},
					"repeat":      map[string]any{"type": "string", "enum": []string{"daily", "weekdays", "weekly"}},
					"channel":     map[string]any{"type": "string", "description": "A channel's id the task reads as your owner, if any"},
					"timeZone":    map[string]any{"type": "string", "description": "The IANA time zone the time of day keeps; the person's when left out"},
				}, "at", "instruction", "repeat"),
			},
			Writes: true, Needs: identity.ScopeAssistantWrite, Confirm: true, Prepare: prepare,
			Run: func(ctx context.Context, p ToolArgs) (ToolOutput, error) { return a.scheduleTask(ctx, j, p) },
		}
	}
	return out
}

// prepareLater parses c's input; a message it names must be in j's
// conversation, a channel is a target hooks match.
func (a *Kit) prepareLater(ctx context.Context, j chat.AnswerJob, c *runs.ToolCall) (ToolArgs, error) {
	raw, err := json.Marshal(c.Input)
	if err != nil {
		return ToolArgs{}, ErrToolInput
	}
	var in laterInput
	if json.Unmarshal(raw, &in) != nil {
		return ToolArgs{}, ErrToolInput
	}
	p := ToolArgs{later: in, Targets: []string{"channels/" + j.ChannelID.String()}}
	if in.Message != "" {
		id, err := uuid.Parse(in.Message)
		if err != nil {
			return ToolArgs{}, ErrToolInput
		}
		if p.message, err = a.inConversation(ctx, j, id); err != nil {
			return ToolArgs{}, err
		}
		p.Targets = append(p.Targets, "messages/"+id.String())
	}
	if in.Channel != "" {
		id, err := uuid.Parse(strings.TrimSuffix(strings.TrimPrefix(in.Channel, "<#"), ">"))
		if err != nil {
			return ToolArgs{}, ErrToolInput
		}
		p.channel = id
		p.Targets = append(p.Targets, "channels/"+id.String())
	}
	return p, nil
}

func (a *Kit) createReminder(ctx context.Context, j chat.AnswerJob, p ToolArgs) (ToolOutput, error) {
	at, err := laterTime(p.later.At)
	if err != nil {
		return ToolOutput{}, err
	}
	r, err := a.Reminders.RemindFor(ctx, j.RequestedBy, j.KeyID, reminders.NewReminder{MessageID: p.message.ID, Text: p.later.Text, RemindAt: at})
	if err != nil {
		return ToolOutput{}, laterError(err)
	}
	return Plain("Reminder set for " + r.RemindAt.UTC().Format(time.RFC3339) + "."), nil
}

// minChainedFollowUp is how soon a woken run may wake again at the
// earliest, so a chain of follow-ups cannot spin.
const minChainedFollowUp = 15 * time.Minute

// scheduleFollowUp sets a follow-up in j's thread. A woken run sets at
// most one (set counts them), at least minChainedFollowUp ahead, one
// deeper in its chain than its own wake, which this module's tasks end
// at MaxFollowUpDepth.
func (a *Kit) scheduleFollowUp(ctx context.Context, j chat.AnswerJob, p ToolArgs, set *atomic.Int32) (ToolOutput, error) {
	at, err := laterTime(p.later.At)
	if err != nil {
		return ToolOutput{}, err
	}
	depth := 1
	if j.Wake != nil {
		depth = j.Wake.Depth + 1
		if at.Before(a.Now().Add(minChainedFollowUp)) {
			return ToolOutput{}, refusal{"A follow-up of a follow-up must be at least 15 minutes ahead."}
		}
		if !set.CompareAndSwap(0, 1) {
			return ToolOutput{}, refusal{"This run has set its one follow-up already."}
		}
	}
	f, err := a.Later.FollowUp(ctx, tasks.NewFollowUp{
		For: j.RequestedBy, KeyID: j.KeyID, ChannelID: j.ChannelID, ThreadRootID: j.ThreadRootID, Asked: j.Asked, Instruction: p.later.Instruction, At: at,
		Depth: depth, AgentDepth: j.AgentDepth, RunID: j.ReplyID, ConfirmedBy: confirmedBy(j, p),
	})
	if err != nil {
		// A refused follow-up was not set, so the run may correct it and try again.
		set.Store(0)
		return ToolOutput{}, laterError(err)
	}
	return Plain("Follow-up set for " + f.RunAt.UTC().Format(time.RFC3339) + "."), nil
}

func (a *Kit) scheduleTask(ctx context.Context, j chat.AnswerJob, p ToolArgs) (ToolOutput, error) {
	at, err := laterTime(p.later.At)
	if err != nil {
		return ToolOutput{}, err
	}
	zone := p.later.TimeZone
	if zone == "" {
		zone = a.TimeZoneOf(ctx, j.RequestedBy)
	}
	t, err := a.Later.Recurring(ctx, tasks.NewRecurring{
		For: j.RequestedBy, KeyID: j.KeyID, ChannelID: p.channel, Instruction: p.later.Instruction, First: at, Repeat: tasks.Repeat(p.later.Repeat), TimeZone: zone,
		AgentDepth: j.AgentDepth, RunID: j.ReplyID, ConfirmedBy: confirmedBy(j, p),
	})
	if err != nil {
		return ToolOutput{}, laterError(err)
	}
	return Plain("Task set; it runs " + string(t.Repeat) + ", first at " + t.RunAt.UTC().Format(time.RFC3339) + "."), nil
}

// confirmedBy is the person who confirmed p's call in a card, who alone
// decides it (hooks.Service.Decide); zero when a rule let it through or
// nobody was asked, so its instruction is the model's, not their words.
func confirmedBy(j chat.AnswerJob, p ToolArgs) uuid.UUID {
	if p.Confirmed {
		return j.RequestedBy
	}
	return uuid.UUID{}
}

func laterTime(raw string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, ErrToolInput
	}
	return at, nil
}

// laterError is what the model reads of a refusal: the tasks' or the reminders'
// own words for a field, a bound or a right; chat's refusals as access.
func laterError(err error) error {
	switch {
	case errors.Is(err, tasks.ErrInvalidInput), errors.Is(err, tasks.ErrConflict), errors.Is(err, tasks.ErrForbidden),
		errors.Is(err, reminders.ErrInvalidInput), errors.Is(err, reminders.ErrConflict), errors.Is(err, reminders.ErrForbidden):
		return refusal{err.Error()}
	case errors.Is(err, chat.ErrNotFound), errors.Is(err, chat.ErrForbidden), errors.Is(err, chat.ErrEncrypted), errors.Is(err, chat.ErrArchived):
		return refusal{"Not possible there: no access, or a channel that takes no text."}
	case errors.Is(err, chat.ErrAnswerHeld):
		return refusal{"Not started: your answer is held for the person who asked, who sees it first, " +
			"as it used their own data; everyone would read the job's result. Do the work within this answer."}
	}
	return err
}

// TimeZoneOf is a person's time zone from their profile, UTC when they
// gave none.
func (a *Kit) TimeZoneOf(ctx context.Context, person uuid.UUID) string {
	people, err := a.People.Directory(ctx)
	if err != nil {
		return "UTC"
	}
	for _, p := range people {
		if p.ID == person && p.TimeZone != "" {
			return p.TimeZone
		}
	}
	return "UTC"
}

// WithLater adds the tools that act later to tools, and their rules to
// c's system prompt; a recurring task only in the person's own run with
// their own assistant. A run nobody asked for gets none: an observer's
// answer, an event rule's and a workflow's step act now or not at all,
// whatever trust rule a person marked "also unattended".
func (a *Kit) WithLater(ctx context.Context, j chat.AnswerJob, c runs.Call, tools map[string]Tool) runs.Call {
	if j.Asked.Unasked() {
		return c
	}
	owned := false
	if runs.HookScopeOf(j).PersonID != (uuid.UUID{}) {
		account, err := a.Accounts.AssistantAccount(ctx, j.AssistantID)
		owned = err == nil && account.OwnerID != nil && *account.OwnerID == j.RequestedBy
	}
	later := a.laterTools(j, owned)
	if len(later) == 0 {
		return c
	}
	maps.Copy(tools, later)
	c.System += laterRules
	return c
}
