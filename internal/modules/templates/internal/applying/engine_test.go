// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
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

// engineWorld applies the shipped templates, as the owner of a channel
// named plans, onto the workflows' engine in memory.
type engineWorld struct {
	t          *testing.T
	engine     *workflowstest.Engine
	s          *applying.Service
	assistants *assistants
	docs       *papers
	directs    *directs
	owner      uuid.UUID
	channel    uuid.UUID
}

// directs opens direct conversations on the engine's chat.
type directs struct {
	applying.NewChannels
	chat   *workflowstest.Chat
	opened uuid.UUID
}

func (d *directs) OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error) {
	d.opened = uuid.NewV7()
	for _, id := range append(others, caller(ctx).UserID) {
		d.chat.Join(d.opened, id, chat.RoleMember)
	}
	return chat.ChannelView{ID: d.opened, Kind: chat.KindDirect}, nil
}

// members reads who is in a channel of the engine's chat.
type members struct{ *workflowstest.Chat }

func (m members) MembersAmong(ctx context.Context, channel uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	all, err := m.MemberIDs(ctx, channel)
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !slices.Contains(all, id) }), err
}

func newEngineWorld(t *testing.T) *engineWorld {
	t.Helper()
	w := &engineWorld{t: t, engine: workflowstest.NewEngine(at(8, 0)), owner: uuid.NewV7(), channel: uuid.NewV7()}
	w.engine.People.Add(w.owner, identity.KindPerson, false)
	w.engine.Chat.Join(w.channel, w.owner, chat.RoleOwner)
	w.engine.Chat.Name(w.channel, "plans")
	w.docs, w.directs = &papers{all: map[uuid.UUID]documents.NewDocument{}}, &directs{chat: w.engine.Chat}
	// The assistant module gives its assistants accounts in identity.
	w.assistants = &assistants{all: map[uuid.UUID]assistant.Assistant{}, skills: &skills{},
		created: func(id uuid.UUID) { w.engine.People.Add(id, identity.KindAssistant, false) }}
	tpl, err := templates.NewService(templates.Ports{
		Owners: templatestest.Owners(t, w.engine.Workflows, skillFormat{}), Shipped: definitions.FS, Store: &templatestest.Store{},
		Audit: templatestest.Audit{},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.s = applying.NewService(applying.Ports{
		Templates: tpl, Assistants: w.assistants, Chat: members{w.engine.Chat}, Channels: w.engine.Chat, NewChannels: w.directs,
		Workflows: w.engine.Workflows, DataSets: w.engine.DataSets, Documents: w.docs,
		Store: &templatestest.Store{}, Audit: &auditLog{}, Now: w.engine.Now,
	})
	return w
}

// standup applies the Daily standup with its example values in the
// channel, with choice as its assistant.
func (w *engineWorld) standup(choice applying.Choice) applying.Applied {
	w.t.Helper()
	return w.apply(applying.Request{
		TemplateID: "daily-standup", Version: 1, Assistant: choice,
		Values: map[string]any{
			"channel": w.channel.String(), "days": []any{"mon", "tue", "wed", "thu", "fri"}, "questionsAt": "09:00",
			"summaryAt": "11:00", "timeZone": "Europe/Vienna",
			"questions": "Good morning! Please answer in this thread:\n" +
				"1. What did you finish yesterday?\n2. What are you working on today?\n3. Is anything blocking you?",
		},
	})
}

func (w *engineWorld) asOwner() context.Context {
	return identity.WithPrincipal(w.t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleMember})
}

// apply previews and applies r as the owner.
func (w *engineWorld) apply(r applying.Request) applying.Applied {
	w.t.Helper()
	ctx := w.asOwner()
	p, err := w.s.Preview(ctx, r)
	if err != nil || !p.Applicable() {
		w.t.Fatalf("preview %+v %v", p, err)
	}
	r.SkillDigests = map[int]string{}
	for _, part := range p.Parts {
		if part.Skill != nil {
			r.SkillDigests[part.Index] = part.Skill.Digest
		}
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
func (w *engineWorld) run(a applying.Applied, bot uuid.UUID) {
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
	runs, err := w.engine.Runs(ctx, partOf(a, "workflow").ID)
	if err != nil || len(runs) != 1 || runs[0].State != workflows.RunSucceeded {
		w.t.Errorf("runs %+v %v", runs, err)
	}
}

// The Daily standup (docs/explanation/templates.md, "Shipped templates"), applied with a new
// assistant: on a weekday the workflow posts the questions at nine and
// at eleven the assistant sums up the answers in their thread.
func TestTheDailyStandupAsksAndSumsUpWithANewAssistant(t *testing.T) {
	w := newEngineWorld(t)
	a := w.standup(applying.Choice{Owner: assistant.OwnerMe, Provider: "anthropic", Model: "claude-sonnet-5-5"})
	bot := a.Parts[0].ID
	if !a.Parts[0].Created || w.assistants.all[bot].Instructions == "" {
		t.Fatalf("the assistant %+v", w.assistants.all[bot])
	}
	w.run(a, bot)
}

// Applied with an existing assistant, the workflow's assistant step
// names it, and it keeps its instructions.
func TestTheDailyStandupRunsWithAnExistingAssistant(t *testing.T) {
	w := newEngineWorld(t)
	bot := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Helper", OwnerID: &w.owner}
	bot.Instructions, bot.Provider, bot.Model = "Be brief.", "anthropic", "claude-sonnet-5-5"
	w.assistants.all[bot.ID] = bot
	w.engine.People.Add(bot.ID, identity.KindAssistant, false)
	a := w.standup(applying.Choice{ID: bot.ID})
	if a.Parts[0].Created || a.Parts[0].ID != bot.ID || w.assistants.all[bot.ID].Instructions != "Be brief." {
		t.Fatalf("applied %+v", a.Parts)
	}
	w.run(a, bot.ID)
}

// The Dashboard: once a person turned its workflow on, what another system
// posts to its URL is a row of the data set its document shows; the same
// time again replaces it.
func TestTheDashboardsWebhookWritesARow(t *testing.T) {
	w := newEngineWorld(t)
	a := w.apply(applying.Request{TemplateID: "dashboard", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channel": w.channel.String(), "title": "Shop", "figure": "Orders", "about": "Orders of each day.",
	}})
	flow, set := partOf(a, "workflow").ID, partOf(a, "dataset").ID
	post := func(body string) []datasets.Cells {
		t.Helper()
		if err := w.engine.Webhook(t.Context(), flow, body); err != nil {
			t.Fatal(err)
		}
		page, err := w.engine.DataSets.Rows(w.asOwner(), set, uuid.UUID{}, 10)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]datasets.Cells, len(page.Items))
		for i, r := range page.Items {
			out[i] = r.Cells
		}
		return out
	}
	if rows := post(`{"time":"2026-12-21T08:00:00Z","value":11,"note":""}`); len(rows) != 0 {
		t.Errorf("before it is turned on: %v", rows)
	}
	made, err := w.engine.Workflows.Get(w.asOwner(), flow)
	if err != nil || made.Name != "Dashboard: Orders" {
		t.Fatalf("the workflow %+v %v", made, err)
	}
	if _, err := w.engine.Workflows.Update(w.asOwner(), flow, workflows.Change{Version: made.Version, Enabled: new(true)}); err != nil {
		t.Fatal(err)
	}
	post(`{"time":"2026-12-21T08:00:00Z","value":12,"note":"until eight"}`)
	rows := post(`{"time":"2026-12-21T08:00:00Z","value":13,"note":"corrected"}`)
	if len(rows) != 1 || rows[0]["value"] != 13.0 || rows[0]["time"] != "2026-12-21T08:00:00Z" || rows[0]["note"] != "corrected" {
		t.Errorf("rows %v", rows)
	}
	if text := w.docs.all[partOf(a, "document").ID].Markdown; !strings.Contains(text, "dataSetId="+set.String()) {
		t.Errorf("the document shows another data set: %s", text)
	}
}

// The Weekly digest: when it is due the assistant is asked in the
// applier's direct conversation, for them, to sum up the channel it reads
// as them, by its name. What it gets of that channel is the assistant
// module's to test (reading.Reader).
func TestTheWeeklyDigestAsksForTheChannelsWeek(t *testing.T) {
	w := newEngineWorld(t)
	a := w.apply(applying.Request{TemplateID: "weekly-digest", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channels": []any{w.channel.String()}, "days": []any{"mon"}, "time": "09:00", "timeZone": "Europe/Vienna",
	}})
	for _, step := range []time.Time{at(8, 0), at(8, 59)} {
		if err := w.engine.Move(t.Context(), step); err != nil || len(w.engine.Chat.Wakes()) != 0 {
			t.Fatalf("before it is due: %+v %v", w.engine.Chat.Wakes(), err)
		}
	}
	if err := w.engine.Move(t.Context(), at(9, 0)); err != nil {
		t.Fatal(err)
	}
	wakes := w.engine.Chat.Wakes()
	if len(wakes) != 1 {
		t.Fatalf("asked %+v", wakes)
	}
	got := wakes[0]
	if got.AssistantID != a.Parts[0].ID || got.For != w.owner || got.ChannelID != w.directs.opened {
		t.Errorf("asked %+v; want the assistant in %v for %v", got, w.directs.opened, w.owner)
	}
	if got.Wake.ScopeID != w.channel || !got.Wake.Personal || !strings.HasPrefix(got.Wake.Instruction, "plans: ") {
		t.Errorf("to read %+v; want %v", got.Wake, w.channel)
	}
	w.engine.Chat.CloseAnswer(got.ReplyID, "## plans\n\nNothing was decided.")
	if err := w.engine.AnswerChanged(t.Context(), got.ReplyID); err != nil {
		t.Fatal(err)
	}
	runs, err := w.engine.Runs(t.Context(), partOf(a, "workflow").ID)
	if err != nil || len(runs) != 1 || runs[0].State != workflows.RunSucceeded {
		t.Errorf("runs %+v %v", runs, err)
	}
}
