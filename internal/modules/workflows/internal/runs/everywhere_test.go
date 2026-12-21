// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"encoding/json/v2"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// deployCommand is a registered command's copy: it works everywhere,
// calls with today's payload and answers with the reply.
// deploy is a confirmed copy of a registered command.
func (w *world) deploy(visibility string) workflows.Workflow {
	w.t.Helper()
	w.accounts.mu.Lock()
	w.accounts.admins = map[uuid.UUID]bool{w.admin: true}
	w.accounts.mu.Unlock()
	wf := w.workspace(deployCommand(visibility))
	if _, err := w.defs.Confirm(w.as(w.admin), wf.ID); err != nil {
		w.t.Fatal(err)
	}
	return wf
}

func deployCommand(visibility string) string {
	return `{"trigger":{"kind":"command","command":"deploy","everywhere":true,"visibility":"` + visibility + `"},"steps":[
	  {"id":"call","kind":"call","url":"https://ci.example.org/deploy","body":"event"},
	  {"id":"answer","kind":"post","text":"{{steps.call.reply}}","answer":true},
	  {"id":"after","kind":"post","text":"after","thread":"none"}]}`
}

// A copied command answers in the request as its registered command did:
// it calls with the caller's view of the place and thread, and its
// account posts the reply in the caller's thread, joining at its first
// answer; the steps after the answer run after the request.
func TestACommandThatWorksEverywhereAnswersInTheRequest(t *testing.T) {
	w := newWorld(t)
	wf := w.deploy("public")
	w.integrations.Answer = integrations.CallOutcome{Delivered: true, StatusCode: 200, Answer: []byte(`{"text":"Deployed"}`)}
	root := w.chat.message(w.channel, w.member, "ship it?", identity.KindPerson)
	run := module.SlashRun{Name: "deploy", Arguments: "prod", ThreadRootID: root}
	got, ok, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), run)
	if err != nil || !ok || got.Visibility != module.SlashPublic {
		t.Fatalf("run: %+v %v %v", got, ok, err)
	}
	posts := w.chat.posted()
	if len(posts) != 1 || posts[0].id != got.MessageID || posts[0].text != "Deployed" || posts[0].root != root || posts[0].author != wf.AccountID {
		t.Fatalf("posts %+v; want the reply in the caller's thread", posts)
	}
	calls := w.integrations.Calls()
	var sent integrations.SlashCommandPayload
	if len(calls) != 1 || json.Unmarshal(calls[0].Body, &sent) != nil || sent.Arguments != "prod" || sent.ThreadRootID != root ||
		sent.UserID != w.member || sent.ChannelID != w.channel || sent.Visibility != "public" || sent.Command != "deploy" {
		t.Errorf("calls %+v, payload %+v", calls, sent)
	}
	w.work()
	if posts := w.chat.posted(); len(posts) != 2 || posts[1].text != "after" {
		t.Errorf("posts %+v; want the step after the answer after the request", posts)
	}
}

// A private command, an empty reply and a direct conversation answer the
// caller alone, and nothing is posted.
func TestACommandThatWorksEverywhereAnswersPrivately(t *testing.T) {
	w := newWorld(t)
	w.deploy("private")
	w.integrations.Answer = integrations.CallOutcome{Delivered: true, StatusCode: 200, Answer: []byte(`{"markdown":"Only you"}`)}
	got, _, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "deploy"})
	if err != nil || got.Visibility != module.SlashPrivate || got.Markdown != "Only you" {
		t.Fatalf("private: %+v %v", got, err)
	}
	if posts := w.chat.posted(); len(posts) != 0 {
		t.Errorf("posts %+v", posts)
	}
	direct := uuid.NewV7()
	w.chat.members[direct] = map[uuid.UUID]chat.Role{w.member: chat.RoleMember, w.owner: chat.RoleMember}
	w.chat.kinds = map[uuid.UUID]chat.Kind{direct: chat.KindDirect}
	pub := w.workspace(`{"trigger":{"kind":"command","command":"status","everywhere":true},"steps":[
	  {"id":"answer","kind":"post","text":"All green","answer":true}]}`)
	got, _, err = w.runs.Commands().Run(w.as(w.member), w.at(w.member, direct), module.SlashRun{Name: "status"})
	if err != nil || got.Visibility != module.SlashPrivate || got.Markdown != "All green" {
		t.Errorf("a direct conversation: %+v %v", got, err)
	}
	if posts := w.chat.posted(); len(posts) != 0 {
		t.Errorf("%s posted %+v", pub.Name, posts)
	}
}
