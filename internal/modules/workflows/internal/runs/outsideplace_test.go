// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Two branches that ask one agent in the run's thread each get the answer
// to their own question: the second asks at the top, in a thread of its
// own, and the agent just answers where it was asked.
func TestTwoQuestionsToOneAgentGetTheirOwnAnswers(t *testing.T) {
	w := newWorld(t)
	agent := w.outside.agent
	w.accounts.kinds[agent] = identity.KindService
	w.chat.join(w.channel, agent)
	branch := func(id string) string {
		return `{"steps":[{"id":"` + id + `","kind":"agent","agentId":"` + agent.String() + `","instruction":"Ask ` + id + `"},
		  {"id":"say_` + id + `","kind":"post","text":"` + id + ` got {{steps.` + id + `.text}}"}]}`
	}
	wf := w.create(`{"trigger":{"kind":"command"},"steps":[{"id":"first","kind":"post","text":"starts"},
	  {"id":"fork","kind":"parallel","branches":[` + branch("a") + "," + branch("b") + `]}]}`)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || len(w.chat.posts) != 3 {
		t.Fatalf("run %s %s, posts %+v", d.State, d.Error, w.chat.posts)
	}
	thread, a, b := w.chat.posts[0].id, w.chat.posts[1], w.chat.posts[2]
	if a.root != thread || b.root != (uuid.UUID{}) || !strings.HasSuffix(b.text, "Ask b") {
		t.Fatalf("asked %+v and %+v; want the second at the top", a, b)
	}
	w.agentPosts(b.id, "for b")
	w.agentPosts(thread, "for a")
	if d := w.run(started.ID); d.State != workflows.RunSucceeded {
		t.Fatalf("run %s %s", d.State, d.Error)
	}
	for _, want := range []string{"a got for a", "b got for b"} {
		i := slices.IndexFunc(w.chat.posts, func(p post) bool { return p.text == want })
		if i < 0 || w.chat.posts[i].root != thread {
			t.Errorf("no %q in the run's thread: %+v", want, w.chat.posts)
		}
	}
}

// The question has an id of its own: under the step's effect id the
// release before finds nothing it could take for the answer.
func TestTheQuestionIsNotTheStepsEffect(t *testing.T) {
	w := newWorld(t)
	run, question := w.asksOutside("")
	effect := w.run(run).Steps[0].EffectID
	if question.id[6]>>4 != 7 || [6]byte(question.id[:6]) != [6]byte(effect[:6]) {
		t.Errorf("question %v; want a UUIDv7 of the effect's time, %v", question.id, effect)
	}
	if _, found := w.chat.messages[effect]; found || question.id == effect || w.outsideCall().ID != effect {
		t.Errorf("question %v, call %v of the effect %v", question.id, w.outsideCall().ID, effect)
	}
}

// A member that leaves the place while the step waits is missed once the
// step looks again, not at its deadline.
func TestAnAgentThatLeftFailsTheStep(t *testing.T) {
	w := newWorld(t)
	run, _ := w.asksOutside("")
	w.chat.mu.Lock()
	delete(w.chat.members[w.channel], w.outside.agent)
	w.chat.mu.Unlock()
	w.now = w.now.Add(lookAgain)
	w.round()
	w.ended(run, workflows.RunFailed, workflows.ErrorAgentLost, invocations.OutcomeStopped)
}

// An answer whose event another job hears at the same time still wakes the
// run, whoever closes the call.
func TestAnAnswerHeardTwiceWakesTheRun(t *testing.T) {
	w := newWorld(t)
	run, question := w.asksOutside("")
	w.outside.answering = func(id, reply uuid.UUID) {
		if ok, err := w.outside.calls.AnswerStepCall(t.Context(), id, reply); err != nil || !ok {
			t.Errorf("the other job: %t, %v", ok, err)
		}
	}
	w.agentPosts(question.id, "It holds.")
	w.ended(run, workflows.RunSucceeded, "", invocations.OutcomeAnswered)
}

// A question longer than a message fails the step with why, and nothing is
// posted or asked.
func TestAQuestionTooLongFailsTheStep(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.outside.agent)
	started, err := w.runs.Start(w.as(w.member), w.outsideFlow("").ID, strings.Repeat("ä", chat.MaxMarkdown))
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	d := w.run(started.ID)
	if d.State != workflows.RunFailed || d.Steps[0].Error != workflows.ErrorInputTooLong {
		t.Errorf("run %s %s, steps %+v; want inputTooLong", d.State, d.Error, d.Steps)
	}
	if len(w.chat.posts) != 0 || len(w.outside.store.Invocations()) != 0 {
		t.Errorf("posts %d, calls %+v; want none", len(w.chat.posts), w.outside.store.Invocations())
	}
}

// A channel's upkeep asks no agent outside, whatever its stored version
// names.
func TestAnUpkeepAsksNoAgentOutside(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	wf, err := w.defs.Create(w.as(w.owner), workflows.Request{
		Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Channel upkeep", BuiltIn: workflows.BuiltInUpkeep,
		Definition: []byte(`{"trigger":{"kind":"command"},"steps":[{"id":"upkeep","kind":"agent","agentId":"` + w.bot.String() + `","instruction":"x"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	w.accounts.kinds[w.bot] = identity.KindService
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.Error != workflows.ErrorAgentLost || len(w.chat.posts) != 0 {
		t.Errorf("run %s %s, posts %+v; want agentLost and none", d.State, d.Error, w.chat.posts)
	}
}
