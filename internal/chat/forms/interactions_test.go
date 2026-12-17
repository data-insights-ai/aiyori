// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package forms_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// approval is a form with a reason, a choice and two buttons.
const approval = `{"components":[
	{"id":"root","component":"Column","children":["q","reason","env","ok","no"]},
	{"id":"q","component":"Text","text":"Deploy 1.4?","variant":"heading"},
	{"id":"reason","component":"TextField","label":"Reason","name":"reason","required":true,"maxLength":200},
	{"id":"env","component":"ChoicePicker","label":"Where","name":"env","options":[{"value":"prod","label":"Production"},{"value":"stage","label":"Staging"}]},
	{"id":"ok","component":"Button","label":"Approve","action":"approve","variant":"primary"},
	{"id":"no","component":"Button","label":"Reject","action":"reject","variant":"danger"}
]}`

func parsed(t *testing.T, raw string) rich.UI {
	t.Helper()
	ui, err := rich.ParseUI([]byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return ui
}

func TestAUIIsHeldToTheCatalog(t *testing.T) {
	parsed(t, approval)
	// The zero-width joiner of an emoji sequence is no format character to refuse.
	parsed(t, `{"components":[{"id":"root","component":"Button","label":"Ship \ud83d\udc69\u200d\ud83d\udcbb","action":"a"}]}`)
	// column opens a root with the children t and b; button is b and closes the list.
	const column = `{"components":[{"id":"root","component":"Column","children":["t","b"]},`
	const button = `{"id":"b","component":"Button","label":"x","action":"a"}]}`
	for name, raw := range map[string]string{
		"outside the catalog": `{"components":[{"id":"root","component":"Iframe","text":"x"}]}`,
		"html field":          `{"components":[{"id":"root","component":"Button","label":"x","action":"a","html":"<b>"}]}`,
		"field of another":    `{"components":[{"id":"root","component":"Button","label":"x","action":"a","options":[{"value":"a","label":"b"}]}]}`,
		"no root":             `{"components":[{"id":"top","component":"Button","label":"x","action":"a"}]}`,
		"orphan":              `{"components":[{"id":"root","component":"Button","label":"x","action":"a"},{"id":"lost","component":"Divider"}]}`,
		"cycle":               `{"components":[{"id":"root","component":"Column","children":["b","root"]},` + button,
		"no button":           `{"components":[{"id":"root","component":"Text","text":"hi"}]}`,
		"control character":   `{"components":[{"id":"root","component":"Button","label":"x\u0007","action":"a"}]}`,
		"bidi override":       `{"components":[{"id":"root","component":"Button","label":"Approve\u202egnirts","action":"a"}]}`,
		"tag characters":      column + `{"id":"t","component":"Text","text":"hi\udb40\udc41"},` + button,
		"format in a cell":    column + `{"id":"t","component":"Table","columns":["a"],"rows":[["\u2066x"]]},` + button,
		"ragged table":        column + `{"id":"t","component":"Table","columns":["a","b"],"rows":[["1"]]},` + button,
	} {
		if _, err := rich.ParseUI([]byte(raw)); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v, want chat.ErrInvalidInput", name, err)
		}
	}
}

// postForm posts the approval form to #general as ada.
func postForm(t *testing.T, a *assistants.Answers, n chat.NewInteraction) chat.MessageView {
	t.Helper()
	n.UI = parsed(t, approval)
	m, err := a.Messages.Post(a.Ada, a.General, chat.NewMessage{Interaction: &n})
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	a.Store.Events()
	return m
}

func TestTheFirstAnswerClosesAMessageAndOnlyItsSenderReadsTheValues(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := postForm(t, a, chat.NewInteraction{})
	if m.Interaction == nil || m.Markdown != "" {
		t.Fatalf("posted %+v", m)
	}
	for name, values := range map[string]map[string]rich.FieldValue{
		"required missing": {"env": {Selected: []string{"prod"}}},
		"unknown field":    {"reason": {Text: "x"}, "other": {Text: "y"}},
		"wrong kind":       {"reason": {Checked: true}},
		"not an option":    {"reason": {Text: "x"}, "env": {Selected: []string{"dev"}}},
		"blank required":   {"reason": {Text: "   "}},
		"selected twice":   {"reason": {Text: "x"}, "env": {Selected: []string{"prod", "prod"}}},
	} {
		if _, err := a.Forms.AnswerInteraction(a.Bob, m.ID, "approve", values); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v, want chat.ErrInvalidInput", name, err)
		}
	}
	if _, err := a.Forms.AnswerInteraction(a.Bob, m.ID, "launch", map[string]rich.FieldValue{"reason": {Text: "x"}}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an action of no button: %v", err)
	}
	values := map[string]rich.FieldValue{"reason": {Text: "tested"}, "env": {Selected: []string{"stage"}}}
	got, err := a.Forms.AnswerInteraction(a.Bob, m.ID, "approve", values)
	if err != nil {
		t.Fatalf("answer: %v", err)
	}
	if got.Interaction == nil || !got.Interaction.Closed() || got.Interaction.CanAnswer || got.Interaction.Answers.Mine == nil {
		t.Errorf("bob sees %+v", got.Interaction)
	}
	events := a.Store.Events()
	if !slices.ContainsFunc(events, func(e chat.Event) bool {
		return e.Type == chat.InteractionAnswered && e.MessageID == m.ID && e.UserID == a.BobID && e.Topic == chat.ChannelTopic(a.General)
	}) {
		t.Errorf("events %+v, want interaction.answered", events)
	}
	if _, err := a.Forms.AnswerInteraction(a.Ada, m.ID, "reject", map[string]rich.FieldValue{"reason": {Text: "no"}}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("an answer to a closed message: %v, want chat.ErrConflict", err)
	}
	seen, err := a.Service.Message(a.Ada, m.ID)
	if err != nil || seen.Interaction.Answers.Count != 1 || seen.Interaction.Answers.Last.UserID != a.BobID || seen.Interaction.Answers.Last.Values != nil {
		t.Errorf("ada sees %+v (%v)", seen.Interaction, err)
	}
	page, err := a.Forms.InteractionAnswers(a.Ada, m.ID, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 1 || page.Items[0].Values["env"].Selected[0] != "stage" || page.Items[0].Action != "approve" {
		t.Errorf("the sender reads %+v (%v)", page.Items, err)
	}
	if _, err := a.Forms.InteractionAnswers(a.Bob, m.ID, uuid.UUID{}, 0); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("someone else reads the answers: %v, want chat.ErrForbidden", err)
	}
}

func TestOnlyTheNamedPeopleAnswer(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := postForm(t, a, chat.NewInteraction{People: []uuid.UUID{a.AdaID}})
	if seen, err := a.Service.Message(a.Bob, m.ID); err != nil || seen.Interaction.CanAnswer {
		t.Errorf("bob may answer: %+v (%v)", seen.Interaction, err)
	}
	if _, err := a.Forms.AnswerInteraction(a.Bob, m.ID, "reject", map[string]rich.FieldValue{"reason": {Text: "no"}}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("bob answers: %v, want chat.ErrForbidden", err)
	}
	if _, err := a.Forms.AnswerInteraction(a.Ada, m.ID, "reject", map[string]rich.FieldValue{"reason": {Text: "no"}}); err != nil {
		t.Errorf("ada answers: %v", err)
	}
}

func TestEachAnswersOnceUntilTheSenderClosesIt(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := postForm(t, a, chat.NewInteraction{PerPerson: true})
	answer := map[string]rich.FieldValue{"reason": {Text: "fine"}}
	if _, err := a.Forms.AnswerInteraction(a.Ada, m.ID, "approve", answer); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Forms.AnswerInteraction(a.Ada, m.ID, "approve", answer); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a second answer: %v, want chat.ErrConflict", err)
	}
	if _, err := a.Forms.UpdateInteraction(a.Bob, m.ID, chat.InteractionChange{Close: true}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("bob closes ada's message: %v, want chat.ErrForbidden", err)
	}
	updated := parsed(t, strings.Replace(approval, "Deploy 1.4?", "Deployed", 1))
	got, err := a.Forms.UpdateInteraction(a.Ada, m.ID, chat.InteractionChange{UI: &updated, Close: true})
	if err != nil || !got.Interaction.Closed() || got.Interaction.UI.Components[1].Text != "Deployed" || !got.Interaction.PerPerson {
		t.Fatalf("update: %+v (%v)", got.Interaction, err)
	}
	if _, err := a.Forms.AnswerInteraction(a.Bob, m.ID, "approve", answer); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("bob answers a closed message: %v, want chat.ErrConflict", err)
	}
	if !slices.ContainsFunc(a.Store.Events(), func(e chat.Event) bool { return e.Type == chat.InteractionUpdated && e.MessageID == m.ID }) {
		t.Error("no interaction.updated")
	}
}

func TestAnAnswerToAnAssistantsFormWakesItInTheThread(t *testing.T) {
	a := assistants.NewAnswers(t)
	root := a.Post(t, a.Ada, a.General, "deploy? "+chattest.Mention(a.Bot), uuid.UUID{})
	job := a.Store.Jobs()[0]
	ui := parsed(t, approval)
	bot := a.As(a.Bot)
	wake := chat.InteractionWake{Asked: job.Asked, For: job.RequestedBy}
	if err := a.Forms.ShowInteraction(a.As(a.Other), job.ReplyID, chat.NewInteraction{UI: ui}, wake); err == nil {
		t.Error("another assistant shows a form on bot's answer")
	}
	if err := a.Forms.ShowInteraction(bot, job.ReplyID, chat.NewInteraction{UI: ui, People: []uuid.UUID{a.BobID}}, wake); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a form of ada's run for bob: %v, want chat.ErrInvalidInput", err)
	}
	if err := a.Forms.ShowInteraction(bot, job.ReplyID, chat.NewInteraction{UI: ui}, wake); err != nil {
		t.Fatalf("show: %v", err)
	}
	if err := a.Writing.WriteAnswer(bot, job.ReplyID, "Shall I?", chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	// The wake runs with ada's scopes and payer: bob, in the channel too,
	// may not start it.
	if seen, err := a.Service.Message(a.Bob, job.ReplyID); err != nil || seen.Interaction.CanAnswer {
		t.Errorf("bob may answer: %+v (%v)", seen.Interaction, err)
	}
	if _, err := a.Forms.AnswerInteraction(a.Bob, job.ReplyID, "approve", map[string]rich.FieldValue{"reason": {Text: "go"}}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("bob answers ada's run: %v, want chat.ErrForbidden", err)
	}
	if _, err := a.Forms.AnswerInteraction(a.Ada, job.ReplyID, "approve", map[string]rich.FieldValue{"reason": {Text: "go"}}); err != nil {
		t.Fatalf("answer: %v", err)
	}
	jobs := a.Store.Jobs()
	if len(jobs) != 1 || jobs[0].Wake == nil || jobs[0].Wake.Kind != wakes.WakeAnswer || jobs[0].Wake.ItemID != job.ReplyID ||
		jobs[0].Wake.AnsweredBy != a.AdaID || jobs[0].RequestedBy != a.AdaID || jobs[0].ThreadRootID != root.ID || jobs[0].AssistantID != a.Bot {
		t.Fatalf("jobs %+v, want the wake of ada's answer", jobs)
	}
	got, err := a.Forms.InteractionAnswerOf(bot, job.ReplyID, a.AdaID)
	if err != nil || got.Values["reason"].Text != "go" {
		t.Errorf("bot reads %+v (%v)", got, err)
	}
	if _, err := a.Forms.InteractionAnswerOf(a.Bob, job.ReplyID, a.AdaID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("bob reads ada's answer to bot: %v, want chat.ErrForbidden", err)
	}
}

func TestOnlyAMemberSenderChangesAFormAndAPersonWithinTheEditWindow(t *testing.T) {
	h := chattest.NewStack(t, chat.WithWorkspace(editWindow{minutes: 10}))
	buttons := forms.New(h.Service, h.Store)
	owner, _ := h.Member()
	c := h.Channel(owner, "team", chat.KindPublic)
	ada, adaID := h.Member()
	if _, err := h.Channels.Join(ada, c.ID); err != nil {
		t.Fatal(err)
	}
	m, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Interaction: &chat.NewInteraction{UI: parsed(t, approval), PerPerson: true}})
	if err != nil {
		t.Fatal(err)
	}
	reworded := parsed(t, strings.Replace(approval, "Deploy 1.4?", "Delete everything?", 1))
	h.Now = h.Now.Add(11 * time.Minute)
	if _, err := buttons.UpdateInteraction(ada, m.ID, chat.InteractionChange{UI: &reworded}); !errors.Is(err, chat.ErrExpired) {
		t.Errorf("a person rewords a form after the edit window: %v, want chat.ErrExpired", err)
	}
	if err := h.Channels.RemoveMember(ada, c.ID, adaID); err != nil {
		t.Fatal(err)
	}
	if _, err := buttons.UpdateInteraction(ada, m.ID, chat.InteractionChange{Close: true}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("the sender closes it after leaving: %v, want chat.ErrForbidden", err)
	}
	if _, err := buttons.InteractionAnswers(ada, m.ID, uuid.UUID{}, 0); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("the sender reads the answers after leaving: %v, want chat.ErrForbidden", err)
	}
	if _, err := h.Channels.Join(ada, c.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := buttons.UpdateInteraction(ada, m.ID, chat.InteractionChange{Close: true}); err != nil || !got.Interaction.Closed() {
		t.Errorf("closing after the edit window: %+v (%v)", got.Interaction, err)
	}
}

func TestAnswersGoWithTheMessageAndTheAccountAndAreExported(t *testing.T) {
	h := chattest.NewStack(t)
	buttons, kept := forms.New(h.Service, h.Store), records.New(h.Service, h.Store)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	post := func() chat.MessageView {
		m, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "Deploy?", Interaction: &chat.NewInteraction{UI: parsed(t, approval), PerPerson: true}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := buttons.AnswerInteraction(bob, m.ID, "approve", map[string]rich.FieldValue{"reason": {Text: "mine"}}); err != nil {
			t.Fatal(err)
		}
		return m
	}
	gone, answered := post(), post()
	if !slices.Contains(h.Audit.Actions(), audit.InteractionAnswered) {
		t.Errorf("audit %v, want interaction.answered", h.Audit.Actions())
	}
	if err := h.Messages.Delete(ada, gone.ID); err != nil {
		t.Fatal(err)
	}
	data, err := kept.PersonalDataOf(t.Context(), bobID)
	if err != nil || len(data.Answers) != 1 || data.Answers[0].MessageID != answered.ID || data.Answers[0].Values["reason"].Text != "mine" {
		t.Fatalf("bob's export %+v (%v)", data.Answers, err)
	}
	if err := kept.EraseMember(t.Context(), bobID, nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := kept.PersonalDataOf(t.Context(), bobID); len(data.Answers) != 0 {
		t.Errorf("after erasure %+v", data.Answers)
	}
}

// editWindow is a workspace whose people edit for so many minutes.
type editWindow struct{ minutes int }

func (e editWindow) Workspace(context.Context) (identity.Workspace, error) {
	return identity.Workspace{TimeZone: "UTC", ChannelCreation: identity.WhoEveryone, MaxUploadSize: chat.MaxAttachmentSize,
		MaxAttachments: chat.MaxAttachments, EditWindowMinutes: e.minutes}, nil
}

// A form on an answer held for the person who asked would show the
// conversation what the run read: it is refused.
func TestAHeldAnswerShowsNoForm(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, "deploy? "+chattest.Mention(a.Bot), uuid.UUID{})
	job := a.Store.Jobs()[0]
	if err := a.Writing.HoldAnswer(t.Context(), job.ReplyID, a.AdaID); err != nil {
		t.Fatal(err)
	}
	wake := chat.InteractionWake{Asked: job.Asked, For: job.RequestedBy}
	if err := a.Forms.ShowInteraction(a.As(a.Bot), job.ReplyID, chat.NewInteraction{UI: parsed(t, approval)}, wake); !errors.Is(err, chat.ErrAnswerHeld) {
		t.Errorf("a form on a held answer: %v", err)
	}
}
