// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"encoding/json/v2"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// actionFlow posts the webhook's message and sends the answers to its
// buttons to the step's action URL.
const actionFlow = `{"trigger":{"kind":"webhook"},"steps":[
  {"id":"p","kind":"post","message":"webhook","actionUrl":"https://ci.example.org/answers","thread":"none"}]}`

// answeredAction posts the webhook's message of wf, lets the member answer it
// and hands the answer to the runs, returning the message.
func (w *world) answeredAction(wf workflows.Workflow) uuid.UUID {
	w.t.Helper()
	w.received(wf, `{"text":"Deploy?"}`)
	posts := w.chat.posted()
	if len(posts) != 1 {
		w.t.Fatalf("posts %+v", posts)
	}
	m := posts[0]
	w.chat.mu.Lock()
	w.chat.ask(m.id, m.author, chat.NewInteraction{People: []uuid.UUID{w.member}})
	w.chat.mu.Unlock()
	if !w.chat.answer(m.id, w.member, "deploy", w.now) {
		w.t.Fatal("the member could not answer")
	}
	if err := w.runs.AnsweredAction(context.Background(), m.id, w.member); err != nil {
		w.t.Fatal(err)
	}
	return m.id
}

// An answer goes to the action URL once per message and person, in the
// incoming webhook's answer payload.
func TestAnAnswerGoesToTheActionURL(t *testing.T) {
	w := newWorld(t)
	wf := w.create(actionFlow)
	id := w.answeredAction(wf)
	if err := w.runs.AnsweredAction(context.Background(), id, w.member); err != nil {
		t.Fatal(err)
	}
	calls := w.integrations.Calls()
	if len(calls) != 1 || calls[0].URL != "https://ci.example.org/answers" {
		t.Fatalf("calls %+v", calls)
	}
	var got struct {
		Type   string `json:"type"`
		Answer struct {
			UserID string `json:"userId"`
			Action string `json:"action"`
		} `json:"answer"`
	}
	err := json.Unmarshal(calls[0].Body, &got)
	if err != nil || got.Type != "interaction.answered" || got.Answer.Action != "deploy" || got.Answer.UserID != w.member.String() {
		t.Errorf("body %s, %v", calls[0].Body, err)
	}
}

// A version an API key wrote sends no answer until it is confirmed, nor
// does a workflow turned off.
func TestAnAnswerWaitsForTheConfirmationAndAWorkingWorkflow(t *testing.T) {
	w := newWorld(t)
	key := identity.WithPrincipal(context.Background(), identity.Principal{UserID: w.owner, Role: identity.RoleMember, KeyID: uuid.NewV7()})
	wf, err := w.defs.Create(key, workflows.Request{Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Deploys", Definition: []byte(actionFlow)})
	if err != nil {
		t.Fatal(err)
	}
	w.answeredAction(wf)
	if calls := w.integrations.Calls(); len(calls) != 0 {
		t.Errorf("an unconfirmed version sent %+v", calls)
	}

	w2 := newWorld(t)
	on := w2.create(actionFlow)
	w2.received(on, `{"text":"Deploy?"}`)
	m := w2.chat.posted()[0]
	off := false
	if _, err := w2.defs.Update(w2.as(w2.owner), on.ID, workflows.Change{Version: on.Version, Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	w2.chat.mu.Lock()
	w2.chat.ask(m.id, m.author, chat.NewInteraction{People: []uuid.UUID{w2.member}})
	w2.chat.mu.Unlock()
	w2.chat.answer(m.id, w2.member, "deploy", w2.now)
	if err := w2.runs.AnsweredAction(context.Background(), m.id, w2.member); err != nil {
		t.Fatal(err)
	}
	if calls := w2.integrations.Calls(); len(calls) != 0 {
		t.Errorf("a workflow turned off sent %+v", calls)
	}
}

// A webhook trigger that allows overrides posts the message under the
// display name and emoji its body names; one that does not, under the
// workflow's account.
func TestAWebhookMessageShowsUnderItsNameOnlyWhereAllowed(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		w := newWorld(t)
		trigger := `{"kind":"webhook"}`
		if allowed {
			trigger = `{"kind":"webhook","overrides":true}`
		}
		wf := w.create(`{"trigger":` + trigger + `,"steps":[{"id":"p","kind":"post","message":"webhook","thread":"none"}]}`)
		w.received(wf, `{"text":"Deployed","username":"Deploy bot","icon_emoji":"🚀"}`)
		posts := w.chat.posted()
		if len(posts) != 1 {
			t.Fatalf("posts %+v", posts)
		}
		got := posts[0].persona
		if allowed != (got != nil) || (got != nil && (got.Name != "Deploy bot" || got.Emoji != "🚀")) {
			t.Errorf("allowed %v: persona %+v", allowed, got)
		}
	}
}
