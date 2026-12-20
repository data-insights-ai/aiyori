// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

func skillFiles(name, body string) []skills.File {
	return []skills.File{{Path: "SKILL.md", Content: []byte("---\nname: " + name + "\ndescription: How we write " + name + ".\n---\n" + body)}}
}

// withSkills gives a the skills service on an in-memory store, and adds
// an approved skill of scope and owner as ctx's caller.
func (a *rig) withSkill(ctx context.Context, scope skills.Scope, owner uuid.UUID, name, body string) skills.View {
	a.t.Helper()
	service, ok := a.skills.(*skills.Service)
	if !ok {
		service = skills.NewService(skills.Ports{Store: assistanttest.NewSkills(), Channels: a.chats, Assistants: a.service})
		a.skills = service
	}
	v, err := service.Create(ctx, skills.NewSkill{Scope: scope, OwnerID: owner, Files: skillFiles(name, body)})
	if err != nil {
		a.t.Fatal(err)
	}
	if v, err = service.Approve(ctx, v.ID, v.Digest); err != nil {
		a.t.Fatal(err)
	}
	return v
}

// readSkillCall is a call of read_skill with input.
func readSkillCall(id string, input map[string]any) runs.ToolCall {
	return runs.ToolCall{ID: id, Name: "read_skill", Input: input}
}

// results are the tool results the model read in its second call.
func results(t *testing.T, calls []runs.Call) []runs.ToolResult {
	t.Helper()
	if len(calls) < 2 || len(calls[1].Turns) == 0 {
		t.Fatalf("%d calls", len(calls))
	}
	return calls[1].Turns[0].Results
}

func TestAChannelSkillChangesHowItsAssistantAnswersThereAndNowhereElse(t *testing.T) {
	a := newAnswers(t)
	v := a.withSkill(a.ada, skills.ScopeChannel, a.general, "release-notes", "Answer as a haiku.")
	a.withSkill(a.ada, skills.ScopePerson, uuid.Nil(), "my-notes", "Answer in French.")
	random, err := a.chats.CreateChannel(a.ada, channels.NewChannel{Name: "random", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.chats.AddMember(a.ada, random.ID, a.helper.ID); err != nil {
		t.Fatal(err)
	}
	// A prompt injection cannot make the tool read another scope's skill,
	// nor a file the skill does not have.
	long := strings.Repeat("x", 300)
	a.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{
		readSkillCall("1", map[string]any{"name": "release-notes"}),
		readSkillCall("2", map[string]any{"name": "my-notes"}),
		readSkillCall("3", map[string]any{"name": "release-notes", "path": long}),
	}}}
	if err := a.answerer().Answer(t.Context(), a.ask(mention(a.helper.ID)+" notes please", uuid.UUID{})); err != nil {
		t.Fatal(err)
	}
	if _, err := a.chats.Post(a.ada, random.ID, chat.NewMessage{Markdown: mention(a.helper.ID) + " notes please"}); err != nil {
		t.Fatal(err)
	}
	if err := a.answerer().Answer(t.Context(), a.chatStore.Jobs()[0]); err != nil {
		t.Fatal(err)
	}
	calls := a.writer.Calls()
	if len(calls) != 3 {
		t.Fatalf("%d calls", len(calls))
	}
	general, elsewhere := calls[0], calls[2]
	if !strings.Contains(general.System, `"release-notes"`) || strings.Contains(general.System, "my-notes") || !offers(general, "read_skill") {
		t.Errorf("system in general: %q", general.System)
	}
	read := results(t, calls)
	if read[0].IsError || read[0].Content != "Answer as a haiku." || !read[1].IsError || !read[2].IsError {
		t.Errorf("reads %+v", read)
	}
	if offers(elsewhere, "read_skill") || strings.Contains(elsewhere.System, "release-notes") {
		t.Errorf("in #random: tools %+v, system %q", elsewhere.Tools, elsewhere.System)
	}
	checkSkillReads(t, a, v)
}

// read_skill passes the run's rules like any tool: a skill a rule denies
// is neither listed nor read.
func TestARuleKeepsASkillFromBeingListedOrRead(t *testing.T) {
	a := newAnswers(t)
	a.withSkill(a.ada, skills.ScopeChannel, a.general, "release-notes", "Answer as a haiku.")
	a.withSkill(a.ada, skills.ScopeChannel, a.general, "style", "Be brief.")
	h := hooks.Hook{
		ID: uuid.NewV7(), Scope: hooks.ScopeChannel, OwnerID: a.general, Name: "no notes", Action: hooks.ActionDeny,
		Tools: []string{"read_skill"}, Targets: []string{"skills/release-notes"}, Mode: hooks.ModeActive, CreatedAt: a.now,
	}
	if err := a.rules.InsertHook(t.Context(), h, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	a.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{readSkillCall("1", map[string]any{"name": "release-notes"})}}}
	if err := a.answerer().Answer(t.Context(), a.ask(mention(a.helper.ID)+" notes please", uuid.UUID{})); err != nil {
		t.Fatal(err)
	}
	if s := a.writer.Calls()[0].System; strings.Contains(s, "release-notes") || !strings.Contains(s, `"style"`) {
		t.Errorf("system %q", s)
	}
	if r := results(t, a.writer.Calls())[0]; !r.IsError || !strings.Contains(r.Content, "no such skill") {
		t.Errorf("result %+v", r)
	}
	for _, e := range a.audit.Entries() {
		if e.Action == audit.SkillRead {
			t.Errorf("read despite the rule: %+v", e)
		}
	}
}

// checkSkillReads checks the audit of the reads of v: one whole, then
// one of a path v does not have, cut short.
func checkSkillReads(t *testing.T, a *rig, v skills.View) {
	t.Helper()
	var reads []audit.Entry
	for _, e := range a.audit.Entries() {
		if e.Action == audit.SkillRead {
			reads = append(reads, e)
		}
	}
	if len(reads) != 2 || len(reads[1].Details["path"]) != 255 || reads[1].Outcome != audit.OutcomeFailure {
		t.Fatalf("audit of a path the skill does not have: %+v", reads)
	}
	if reads[0].Target != "skills/"+v.ID.String() || reads[0].Actor != a.helper.ID || reads[0].Details["digest"] != v.Digest ||
		reads[0].Details["payer"] != string(runs.PayerChannel) || reads[0].Details["trigger"] != string(runs.TriggerMention) {
		t.Errorf("audit %+v", reads)
	}
}

func TestACommandUsesThePersonsSkillsAndNoChannels(t *testing.T) {
	a := newAnswers(t)
	a.withSkill(a.ada, skills.ScopeChannel, a.general, "release-notes", "Answer as a haiku.")
	a.withSkill(a.ada, skills.ScopePerson, uuid.Nil(), "my-notes", "Answer in French.")
	a.withSkill(a.admin, skills.ScopeAssistant, a.helper.ID, "helper-style", "Sign with Helper.")
	a.markDefault(a.admin, a.helper.ID, true)
	a.post(a.ada, a.general, "The plan is ready.")
	a.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{readSkillCall("1", map[string]any{"name": "my-notes"})}}}
	if _, _, err := a.run(a.ada, a.general, module.SlashRun{Name: "ask", Arguments: "What is the plan?"}); err != nil {
		t.Fatal(err)
	}
	calls := a.writer.Calls()
	s := calls[0].System
	if !strings.Contains(s, `"my-notes"`) || !strings.Contains(s, `"helper-style"`) ||
		strings.Contains(s, "release-notes") || strings.Contains(s, "You have no tools") {
		t.Errorf("system %q", s)
	}
	if len(calls[0].Tools) != 1 || calls[0].Tools[0].Name != "read_skill" {
		t.Errorf("tools %+v", calls[0].Tools)
	}
	if r := results(t, calls)[0]; r.IsError || r.Content != "Answer in French." {
		t.Errorf("read: %+v", r)
	}
}

// The observer's reply is a channel run: the channel's skills, never
// those of the person it answers, and no proposing: nobody asked it.
func TestAnObserverReplyUsesTheChannelsSkills(t *testing.T) {
	o := newObserved(t, `{"act":"reply"}`)
	o.withProposals()
	o.withSkill(o.ada, skills.ScopeChannel, o.general, "release-notes", "Answer as a haiku.")
	o.withSkill(o.ada, skills.ScopePerson, uuid.Nil(), "my-notes", "Answer in French.")
	o.observe(o.say("Does anyone know when the release is?"))
	jobs := o.chatStore.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("answer jobs %+v", jobs)
	}
	if err := o.observer().Answer(t.Context(), jobs[0]); err != nil {
		t.Fatal(err)
	}
	if len(o.decider.answered) != 1 {
		t.Fatalf("answered %d", len(o.decider.answered))
	}
	s := o.decider.answered[0].System
	if !strings.Contains(s, `"release-notes"`) || strings.Contains(s, "my-notes") {
		t.Errorf("system %q", s)
	}
	if !offers(o.decider.answered[0], "read_skill") || offers(o.decider.answered[0], "react") || offers(o.decider.answered[0], "propose_skill") {
		t.Errorf("tools %+v", o.decider.answered[0].Tools)
	}
}

// TestAnAgentsSkillChangeNamesTheScopeAgent: the browser reads the scope
// as the API names it, not as it is stored.
func TestAnAgentsSkillChangeNamesTheScopeAgent(t *testing.T) {
	ev := assistant.Event{Type: assistant.SkillUpdated, ID: uuid.New(), Scope: "assistant", OwnerID: uuid.New()}
	got, err := ev.Payload()
	if err != nil || !strings.Contains(string(got), `"scope":"agent"`) {
		t.Fatalf("payload = %s, %v; want the scope agent", got, err)
	}
}
