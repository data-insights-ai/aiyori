// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package owntask is the assistants' schedule_task (module.AssistantTools):
// a person's own assistant, asked in their direct conversation with it,
// sets up a workflow of the person's own that runs it on a schedule and
// answers there, as the recurring task did before 0.5.0 (ADR 0037).
package owntask

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/names"
)

// Name is the tool's name, which the assistants offered before 0.5.0 for
// a recurring task.
const Name = "schedule_task"

// group is the tool's group, as the run's index names it.
const group = "workflows"

// Workflows creates a workflow as the person in ctx.
type Workflows interface {
	Create(ctx context.Context, r workflows.Request) (workflows.Workflow, error)
}

// Accounts names an assistant's owner and rebuilds a person as they
// asked.
type Accounts interface {
	AssistantAccount(ctx context.Context, id uuid.UUID) (identity.User, error)
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}

// Channels reads a conversation as the person in ctx; chat answers it.
// Offering the tool writes nothing: it reads the run's conversation,
// never opens one.
type Channels interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
}

// Source is the tool's source.
type Source struct {
	Workflows Workflows
	Accounts  Accounts
	Channels  Channels
	// Now is the clock the first run is bounded by; nil is time.Now.
	Now func() time.Time
}

var _ module.AssistantTools = Source{}

// The repeats the tool takes, as the recurring task's.
var repeats = []string{"daily", "weekdays", "weekly"}

var tool = module.AssistantTool{
	Name: Name,
	Description: "Set up a workflow of your owner's own that runs you on a schedule with their permissions, answering them here: " +
		"daily, on weekdays or weekly at the time of day of the first run. They see, change or delete it under Settings → Workflows.",
	Schema: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"at": map[string]any{
				"type": "string", "format": "date-time",
				"description": "The first run, RFC 3339 with offset: the next time the schedule fires, as it has no later start",
			},
			"instruction": map[string]any{"type": "string", "minLength": 1, "maxLength": 2000, "description": "What to do each time"},
			"repeat":      map[string]any{"type": "string", "enum": repeats},
			"channel":     map[string]any{"type": "string", "description": "A channel you read each time as your owner, by its id or <#id>, if any"},
			"timeZone":    map[string]any{"type": "string", "description": "The IANA time zone the time of day keeps: the person's timeZone"},
		},
		"required":             []string{"at", "instruction", "repeat", "timeZone"},
		"additionalProperties": false,
	},
	// The person says yes to every call, whatever their trust rules, and a
	// rule of either channel, where it answers and what it reads, matches.
	Needs: identity.ScopeWorkflowWrite, Writes: true, Confirm: true, ChannelInputs: []string{"channel"}, Group: group,
}

// Tools implements module.AssistantTools: the tool, only in a run the
// person waits on, of their own assistant, in their direct conversation
// with it.
func (s Source) Tools(ctx context.Context, at module.AssistantToolContext) (module.ToolOffer, error) {
	ok, err := s.own(ctx, at)
	if err != nil || !ok {
		return module.ToolOffer{}, err
	}
	return module.ToolOffer{
		Tools:  []module.AssistantTool{tool},
		Groups: []module.ToolGroup{{Name: group, Does: "Setting up your owner's own workflows (" + Name + ")"}},
	}, nil
}

// own is whether at is a run the tool is offered in.
func (s Source) own(ctx context.Context, at module.AssistantToolContext) (bool, error) {
	if at.Unattended || at.PersonID == (uuid.UUID{}) {
		return false, nil
	}
	a, err := s.Accounts.AssistantAccount(ctx, at.AssistantID)
	if err != nil || a.OwnerID == nil || *a.OwnerID != at.PersonID {
		return false, nil //nolint:nilerr // no assistant of the person's own: nothing to offer
	}
	p, err := s.Accounts.PrincipalOf(ctx, at.PersonID, at.KeyID)
	if identity.Refused(err) {
		return false, nil // a person who may no longer sign in is offered nothing
	}
	if err != nil {
		return false, err
	}
	c, err := s.Channels.Channel(identity.WithPrincipal(ctx, p), at.ChannelID)
	if err != nil {
		return false, nil //nolint:nilerr // a conversation they no longer read is offered nothing
	}
	members := c.DirectMembers()
	return c.Kind == chat.KindDirect && len(members) == 2 && slices.Contains(members, at.PersonID) &&
		slices.Contains(members, at.AssistantID), nil
}

// input is what the tool takes.
type input struct {
	At          string `json:"at"`
	Instruction string `json:"instruction"`
	Repeat      string `json:"repeat"`
	Channel     string `json:"channel,omitempty"`
	TimeZone    string `json:"timeZone"`
}

// maxNames is how many names with a number after the instruction's the
// tool tries before it gives up: the person holds that many already.
const maxNames = 20

// Call implements module.AssistantTools: the workflow, created as the
// person with the key they asked with, under its first line's name.
func (s Source) Call(ctx context.Context, at module.AssistantToolContext, name string, raw jsontext.Value) (module.ToolResult, error) {
	if name != Name {
		return module.ToolResult{}, module.ErrUnknownTool
	}
	t, err := s.task(at, raw)
	if err != nil {
		return module.ToolResult{}, &module.ToolProblem{Err: err}
	}
	if ok, err := s.own(ctx, at); err != nil || !ok {
		return module.ToolResult{}, orElse(err, module.ErrUnknownTool)
	}
	p, err := s.Accounts.PrincipalOf(ctx, at.PersonID, at.KeyID)
	if identity.Refused(err) {
		return module.ToolResult{}, &module.ToolProblem{Err: errors.New("your owner may no longer set up a workflow")}
	}
	if err != nil {
		return module.ToolResult{}, err
	}
	asPerson := identity.WithPrincipal(ctx, p)
	r := workflows.Request{Scope: workflows.ScopePerson, Definition: definition.Scheduled(t)}
	base := names.OfInstruction(t.Instruction)
	for n := 1; n <= maxNames; n++ {
		r.Name = workflows.Numbered(base, n)
		w, err := s.Workflows.Create(asPerson, r)
		switch {
		case errors.Is(err, workflows.ErrNameTaken):
			continue
		case err != nil:
			return module.ToolResult{}, refusal(err)
		}
		return module.ToolResult{Text: fmt.Sprintf("Workflow %q set up; it runs %s at %s.", w.Name, t.Repeat, t.First.Format("15:04"))}, nil
	}
	return module.ToolResult{}, &module.ToolProblem{Err: errors.New("your owner holds too many workflows of this name")}
}

// task is the input as the scheduled agent it sets up, answering in the
// run's conversation.
func (s Source) task(at module.AssistantToolContext, raw jsontext.Value) (definition.ScheduledAgent, error) {
	var in input
	if err := json.Unmarshal(raw, &in); err != nil {
		return definition.ScheduledAgent{}, errors.New("the input is not the tool's")
	}
	first, err := time.Parse(time.RFC3339, in.At)
	if err != nil {
		return definition.ScheduledAgent{}, errors.New("at: a time, RFC 3339 with offset")
	}
	if !first.After(s.now()) {
		return definition.ScheduledAgent{}, errors.New("at: a time after now")
	}
	zone, err := time.LoadLocation(in.TimeZone)
	if in.TimeZone == "" || err != nil {
		return definition.ScheduledAgent{}, errors.New("timeZone: an IANA time zone")
	}
	if !slices.Contains(repeats, in.Repeat) {
		return definition.ScheduledAgent{}, errors.New("repeat: daily, weekdays or weekly")
	}
	// A schedule has no start: it fires at its next slot, so the first run
	// the person says yes to is that slot, never a later one.
	if next := nextSlot(s.now(), first.In(zone), in.Repeat); !first.Equal(next) {
		return definition.ScheduledAgent{}, fmt.Errorf("at: the schedule's next time, %s; a later start is not possible", next.Format(time.RFC3339))
	}
	t := definition.ScheduledAgent{
		AgentID: at.AssistantID, Instruction: in.Instruction, Repeat: in.Repeat, TimeZone: in.TimeZone, First: first.In(zone), Place: at.ChannelID,
	}
	if in.Channel != "" {
		if t.Reads, err = module.ChannelInput(in.Channel); err != nil {
			return definition.ScheduledAgent{}, errors.New("channel: a channel's id")
		}
	}
	return t, nil
}

// refusal is what the model reads of a refused workflow: the workflows
// module's own words for a field, a bound or a right.
func refusal(err error) error {
	_, invalid := errors.AsType[*workflows.Invalid](err)
	switch {
	case invalid, errors.Is(err, workflows.ErrForbidden), errors.Is(err, workflows.ErrConflict),
		errors.Is(err, workflows.ErrInvalidInput):
		return &module.ToolProblem{Err: err}
	}
	return err
}

func orElse(err, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
}

func (s Source) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// nextSlot is the first time after now that a schedule at first's time of
// day in its zone fires on: any day, Monday to Friday, or first's weekday.
func nextSlot(now, first time.Time, repeat string) time.Time {
	loc := first.Location()
	day := now.In(loc)
	for d := range 8 {
		at := time.Date(day.Year(), day.Month(), day.Day()+d, first.Hour(), first.Minute(), 0, 0, loc)
		wd := at.Weekday()
		fires := repeat == "daily" ||
			repeat == "weekdays" && wd != time.Saturday && wd != time.Sunday ||
			repeat == "weekly" && wd == first.Weekday()
		if fires && at.After(now) {
			return at
		}
	}
	return first
}
