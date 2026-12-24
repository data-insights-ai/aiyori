// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// vienna is the standup's time zone; Monday 21 December 2026 is a
// weekday of the standup.
var vienna, _ = time.LoadLocation("Europe/Vienna")

func at(hour, minute int) time.Time { return time.Date(2026, 12, 21, hour, minute, 0, 0, vienna) }

// standupWorld is the Daily standup applied by a channel's owner onto
// the workflows' engine in memory.
type standupWorld struct {
	t          *testing.T
	engine     *workflowstest.Engine
	s          *applying.Service
	assistants *assistants
	owner      uuid.UUID
	channel    uuid.UUID
}

func newStandupWorld(t *testing.T) *standupWorld {
	t.Helper()
	w := &standupWorld{t: t, engine: workflowstest.NewEngine(at(8, 0)), owner: uuid.NewV7(), channel: uuid.NewV7()}
	w.engine.People.Add(w.owner, identity.KindPerson, false)
	w.engine.Chat.Join(w.channel, w.owner, chat.RoleOwner)
	// The assistant module gives its assistants accounts in identity.
	w.assistants = &assistants{all: map[uuid.UUID]assistant.Assistant{}, skills: &skills{},
		created: func(id uuid.UUID) { w.engine.People.Add(id, identity.KindAssistant, false) }}
	tpl, err := templates.NewService(templates.Ports{Owners: templatestest.Owners(t, w.engine.Workflows, skillFormat{}), Shipped: definitions.FS})
	if err != nil {
		t.Fatal(err)
	}
	w.s = applying.NewService(applying.Ports{
		Templates: tpl, Assistants: w.assistants, Channels: w.engine.Chat, Workflows: w.engine.Workflows,
		Store: &templatestest.Store{}, Audit: &auditLog{}, Now: w.engine.Now,
	})
	return w
}

// apply applies the Daily standup with its example values in the
// channel, with choice as its assistant.
func (w *standupWorld) apply(choice applying.Choice) applying.Applied {
	w.t.Helper()
	ctx := identity.WithPrincipal(w.t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleMember})
	r := applying.Request{
		TemplateID: "daily-standup", Version: 1, Assistant: choice,
		Values: map[string]any{
			"channel": w.channel.String(), "days": []any{"mon", "tue", "wed", "thu", "fri"}, "questionsAt": "09:00",
			"summaryAt": "11:00", "timeZone": "Europe/Vienna",
			"questions": "Good morning! Please answer in this thread:\n" +
				"1. What did you finish yesterday?\n2. What are you working on today?\n3. Is anything blocking you?",
		},
	}
	p, err := w.s.Preview(ctx, r)
	if err != nil || !p.Applicable() {
		w.t.Fatalf("preview %+v %v", p, err)
	}
	a, err := w.s.Apply(ctx, r)
	if err != nil {
		w.t.Fatal(err)
	}
	return a
}

// run moves the clock through a standup day: the questions at nine, the
// summary at eleven in the questions' thread, which the assistant
// answers.
func (w *standupWorld) run(a applying.Applied, bot uuid.UUID) {
	w.t.Helper()
	ctx := w.t.Context()
	for _, step := range []time.Time{at(8, 0), at(9, 0)} {
		if err := w.engine.Move(ctx, step); err != nil {
			w.t.Fatal(err)
		}
	}
	posted := w.engine.Chat.Posted()
	if len(posted) != 1 || posted[0].ChannelID != w.channel || !strings.Contains(posted[0].Markdown, "What did you finish yesterday?") {
		w.t.Fatalf("at nine: %+v", posted)
	}
	questions := posted[0].ID
	if err := w.engine.Move(ctx, at(10, 59)); err != nil {
		w.t.Fatal(err)
	}
	if wakes := w.engine.Chat.Wakes(); len(wakes) != 0 {
		w.t.Fatalf("asked before eleven: %+v", wakes)
	}
	if err := w.engine.Move(ctx, at(11, 0)); err != nil {
		w.t.Fatal(err)
	}
	wakes := w.engine.Chat.Wakes()
	if len(wakes) != 1 || wakes[0].AssistantID != bot || wakes[0].ChannelID != w.channel || wakes[0].ThreadRootID != questions {
		w.t.Fatalf("at eleven: %+v; want %v asked in the questions' thread", wakes, bot)
	}
	w.engine.Chat.CloseAnswer(wakes[0].ReplyID, "Finished: the release. Blocked: Bob, on the review.")
	if err := w.engine.AnswerChanged(ctx, wakes[0].ReplyID); err != nil {
		w.t.Fatal(err)
	}
	posted = w.engine.Chat.Posted()
	summary := posted[len(posted)-1]
	if summary.AuthorID != bot || summary.ThreadRootID != questions || !strings.Contains(summary.Markdown, "Blocked: Bob") {
		w.t.Errorf("the summary %+v", summary)
	}
	var workflowID uuid.UUID
	for _, part := range a.Parts {
		if part.Kind == "workflow" {
			workflowID = part.ID
		}
	}
	runs, err := w.engine.Runs(ctx, workflowID)
	if err != nil || len(runs) != 1 || runs[0].State != workflows.RunSucceeded {
		w.t.Errorf("runs %+v %v", runs, err)
	}
}

// The Daily standup (docs/explanation/templates.md, "Shipped templates"), applied with a new
// assistant: on a weekday the workflow posts the questions at nine and
// at eleven the assistant sums up the answers in their thread.
func TestTheDailyStandupAsksAndSumsUpWithANewAssistant(t *testing.T) {
	w := newStandupWorld(t)
	a := w.apply(applying.Choice{Owner: assistant.OwnerMe, Provider: "anthropic", Model: "claude-sonnet-5-5"})
	bot := a.Parts[0].ID
	if !a.Parts[0].Created || w.assistants.all[bot].Instructions == "" {
		t.Fatalf("the assistant %+v", w.assistants.all[bot])
	}
	w.run(a, bot)
}

// Applied with an existing assistant, the workflow's assistant step
// names it, and it keeps its instructions.
func TestTheDailyStandupRunsWithAnExistingAssistant(t *testing.T) {
	w := newStandupWorld(t)
	bot := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Helper", OwnerID: &w.owner}
	bot.Instructions, bot.Provider, bot.Model = "Be brief.", "anthropic", "claude-sonnet-5-5"
	w.assistants.all[bot.ID] = bot
	w.engine.People.Add(bot.ID, identity.KindAssistant, false)
	a := w.apply(applying.Choice{ID: bot.ID})
	if a.Parts[0].Created || a.Parts[0].ID != bot.ID || w.assistants.all[bot.ID].Instructions != "Be brief." {
		t.Fatalf("applied %+v", a.Parts)
	}
	w.run(a, bot.ID)
}
