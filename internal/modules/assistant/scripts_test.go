// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// scripts is an answers harness whose runs may run the scripts of an
// approved skill of the organization in fake sandboxes.
type scripts struct {
	*rig
	runs   *assistanttest.Sandboxes
	box    *assistanttest.Sandbox
	inputs *fetcher
	runner *sandbox.ScriptRunner
}

func newScripts(t *testing.T, capacity int) *scripts {
	t.Helper()
	a := newAnswers(t)
	s := &scripts{rig: a, runs: assistanttest.NewSandboxes(a.rules), inputs: &fetcher{}, box: &assistanttest.Sandbox{
		Result: sandbox.SandboxResult{Output: "converted 3 rows"},
	}}
	a.scripts = s.runs
	a.sandbox = sandbox.SandboxLimits{
		Servers:  map[string]int{"offline": 9, "internet": 9},
		Capacity: runs.Resources{CPUMillis: capacity, MemoryMiB: 4096}, PerPerson: 5, PerChannel: 5, PerTemplate: 5, MaxWait: time.Hour,
	}
	service := skills.NewService(skills.Ports{Store: assistanttest.NewSkills(), Channels: a.chats, Assistants: a.service})
	a.skills = service
	v, err := service.Create(a.admin, skills.NewSkill{Scope: skills.ScopeOrganization, Files: []skills.File{
		{Path: "SKILL.md", Content: []byte("---\nname: convert\ndescription: Converts tables.\n" +
			"metadata:\n  cpu: 500m\n  memory: 256Mi\n  timeout: 30s\n---\nRun scripts/convert.py.")},
		{Path: "scripts/convert.py", Content: []byte("print('converted')\n")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Approve(a.admin, v.ID, v.Digest); err != nil {
		t.Fatal(err)
	}
	s.runner = sandbox.NewScriptRunner(sandbox.ScriptRunnerPorts{
		Runs: s.runs, Sandbox: s.box, Skills: service, Chat: a.chats, Inputs: s.inputs, Audit: a.audit, Now: func() time.Time { return a.now },
	}, a.sandbox)
	return s
}

func runScript(id string, args ...any) runs.ToolCall {
	return runs.ToolCall{ID: id, Name: "run_skill_script", Input: map[string]any{"name": "convert", "script": "scripts/convert.py", "args": args}}
}

// waitingFor asks the helper in general, has the model call the script,
// and returns the job, whose answer then waits for its sandbox.
func (s *scripts) waitingFor(text string) chat.AnswerJob {
	s.t.Helper()
	j := s.askIn(s.general, text)
	s.writer.Rounds = append(s.writer.Rounds, assistanttest.Round{Calls: []runs.ToolCall{runScript("call-"+text, "rows.csv")}})
	s.answer(j)
	return j
}

// run runs every script admission started.
func (s *scripts) run() {
	s.t.Helper()
	for _, id := range s.runs.Started() {
		if err := s.runner.Run(s.t.Context(), id, false); err != nil {
			s.t.Fatal(err)
		}
	}
}

// An approved skill's script runs in a sandbox with its registered
// limits, as nobody's argv in its folder, and the answer goes on with
// what it wrote once it ended.
func TestAnApprovedSkillsScriptRunsInASandboxWithItsLimits(t *testing.T) {
	s := newScripts(t, 2000)
	s.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{runScript("call-1", "rows.csv")}}, {Pieces: []string{"Done."}}}
	j := s.askIn(s.general, "convert rows.csv")
	if !offers(s.firstCall(j), "run_skill_script") {
		t.Fatal("the script is not offered")
	}
	if got := s.reply(j).Answer; got.State != chat.AnswerWaiting || got.WaitingFor != chat.WaitingSandbox || got.Place != 0 {
		t.Fatalf("answer %+v", got)
	}
	s.run()
	specs := s.box.Specs()
	if len(specs) != 1 {
		t.Fatalf("%d runs", len(specs))
	}
	want := runs.Resources{CPUMillis: 500, MemoryMiB: 256, Timeout: 30 * time.Second}
	script := func(f runs.SandboxFile) bool { return f.Path == "scripts/convert.py" && f.Script }
	if spec := specs[0]; spec.Resources != want || spec.Network != "offline" ||
		!slices.Equal(spec.Command, []string{"python3", "scripts/convert.py", "rows.csv"}) || !slices.ContainsFunc(spec.Files, script) {
		t.Errorf("spec %+v", spec)
	}
	for _, resume := range s.rules.Resumed() {
		s.answer(resume)
	}
	if got := s.reply(j); got.Answer.State != chat.AnswerDone {
		t.Fatalf("answer %+v", got.Answer)
	}
	if r := s.writer.Calls()[1].Turns[0].Results[0]; !strings.Contains(r.Content, "converted 3 rows") || r.IsError {
		t.Errorf("the model read %+v", r)
	}
	e, ok := lastEntry(s.audit.Entries(), audit.SkillScriptRun)
	if !ok || e.Details["ended"] != "done" || e.Details["script"] != "scripts/convert.py" || strings.Contains(e.Details["script"], "rows.csv") {
		t.Errorf("audit %+v", e)
	}
}

// firstCall answers j and returns the model's first call.
func (a *rig) firstCall(j chat.AnswerJob) runs.Call {
	a.t.Helper()
	a.answer(j)
	return a.writer.Calls()[0]
}

// Runs beyond the capacity wait in the queue and show their place; when
// one ends, the next starts and the places move up.
func TestRunsBeyondCapacityQueueAndShowTheirPlace(t *testing.T) {
	s := newScripts(t, 500)
	first, second, third := s.waitingFor("one"), s.waitingFor("two"), s.waitingFor("three")
	places := func() []int {
		return []int{s.reply(first).Answer.Place, s.reply(second).Answer.Place, s.reply(third).Answer.Place}
	}
	if got := places(); !slices.Equal(got, []int{0, 1, 2}) {
		t.Fatalf("places %v", got)
	}
	s.run()
	if got := places(); !slices.Equal(got, []int{0, 0, 1}) {
		t.Errorf("after the first ended, places %v", got)
	}
	if len(s.box.Specs()) != 1 || len(s.runs.Started()) != 1 {
		t.Error("the second did not start alone")
	}
}

// A run that exceeds its time is stopped and the model is told, so the
// person hears of it.
func TestAScriptPastItsTimeIsStoppedAndReported(t *testing.T) {
	s := newScripts(t, 2000)
	s.box.Result = sandbox.SandboxResult{ExitCode: -1, Output: "still working", TimedOut: true}
	j := s.waitingFor("slow")
	s.run()
	s.answer(s.rules.Resumed()[0])
	r := s.writer.Calls()[1].Turns[0].Results[0]
	if !strings.Contains(r.Content, `"ended":"timedOut"`) || !strings.Contains(r.Content, "longer than its limit of 30s") {
		t.Errorf("the model read %+v", r)
	}
	if e, _ := lastEntry(s.audit.Entries(), audit.SkillScriptRun); e.Outcome != audit.OutcomeFailure || e.Details["ended"] != "timedOut" {
		t.Errorf("audit %+v", e)
	}
	if got := s.reply(j).Answer.State; got != chat.AnswerDone {
		t.Errorf("answer %s", got)
	}
}

// A job that runs again after the script may have run does not run it
// twice: the run ends as failed and the answer goes on.
func TestARetriedRunDoesNotRunTheScriptTwice(t *testing.T) {
	s := newScripts(t, 2000)
	s.waitingFor("once")
	id := s.runs.Started()[0]
	if err := s.runner.Run(t.Context(), id, true); err != nil {
		t.Fatal(err)
	}
	if len(s.box.Specs()) != 0 {
		t.Error("the script ran again")
	}
	if run, _ := s.runs.Run(t.Context(), id); run.State != sandbox.SandboxFailed {
		t.Errorf("run %s", run.State)
	}
}

// An observer's answer, which no person asked for, gets no script, nor
// does a run without sandboxes; a rule that denies the tool hides it.
func TestAScriptIsOfferedOnlyWhereItMayRun(t *testing.T) {
	cases := map[string]func(s *scripts){
		"no sandbox": func(s *scripts) { s.scripts = nil },
		"denied":     func(s *scripts) { s.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionDeny, "run_skill_script") },
		// An offline skill never runs on a server whose sandboxes have a
		// route out.
		"no offline server": func(s *scripts) { s.sandbox.Servers = map[string]int{"internet": 1} },
	}
	for name, setUp := range cases {
		s := newScripts(t, 2000)
		setUp(s)
		s.writer.Rounds = nil
		j := s.askIn(s.general, name)
		before := len(s.writer.Calls())
		s.answer(j)
		if offers(s.writer.Calls()[before], "run_skill_script") || !strings.Contains(s.writer.Calls()[before].System, "You cannot run a skill's scripts.") {
			t.Errorf("%s: offered", name)
		}
	}
}

// A script that needs more than all sandboxes have is refused at once
// rather than waiting for ever, and a script the skill does not have is
// no script: a message cannot make the tool run another file.
func TestAScriptThatCannotRunIsRefusedAtOnce(t *testing.T) {
	s := newScripts(t, 400)
	other := runScript("call-2")
	other.Input["script"] = "SKILL.md"
	s.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{runScript("call-1"), other}}}
	j := s.askIn(s.general, "convert")
	s.answer(j)
	results := s.writer.Calls()[1].Turns[0].Results
	if !strings.Contains(results[0].Content, "more CPU or memory") || !strings.Contains(results[1].Content, "no such skill or file") {
		t.Errorf("results %+v", results)
	}
	if len(s.runs.Started()) != 0 || s.reply(j).Answer.State != chat.AnswerDone {
		t.Error("a script was queued")
	}
}

func TestAdmissionKeepsWithinCapacityAndLimits(t *testing.T) {
	ada, bob, general, skill := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	small := runs.Resources{CPUMillis: 500, MemoryMiB: 512}
	load := func(person uuid.UUID, r runs.Resources, running bool) sandbox.SandboxLoad {
		return sandbox.SandboxLoad{ID: uuid.NewV7(), Running: running, Network: "offline", Person: person, Channel: general, Template: skill, Resources: r}
	}
	l := sandbox.SandboxLimits{
		Servers: map[string]int{"offline": 9}, Capacity: runs.Resources{CPUMillis: 1500, MemoryMiB: 4096}, PerPerson: 1, PerChannel: 9, PerTemplate: 9,
	}
	running := load(ada, small, true)
	adaNext := load(ada, small, false)
	big := load(bob, runs.Resources{CPUMillis: 1500, MemoryMiB: 512}, false)
	bobSmall := load(bob, small, false)
	got := sandbox.Admit([]sandbox.SandboxLoad{running, adaNext, big, bobSmall}, l)
	// ada has her run going; bob's big one does not fit and holds up his
	// small one behind it, so the large run is not overtaken.
	if len(got.Start) != 0 || got.Places[adaNext.ID] != 1 || got.Places[big.ID] != 2 || got.Places[bobSmall.ID] != 3 {
		t.Errorf("admission %+v", got)
	}
	if got := sandbox.Admit([]sandbox.SandboxLoad{adaNext, bobSmall}, l); len(got.Start) != 2 {
		t.Errorf("within capacity %+v", got)
	}
}

// lastEntry is the newest entry of action.
func lastEntry(entries []audit.Entry, action audit.Action) (audit.Entry, bool) {
	for _, e := range slices.Backward(entries) {
		if e.Action == action {
			return e, true
		}
	}
	return audit.Entry{}, false
}

// A script that finds no sandbox within MaxWait closes its answer as
// timed out.
func TestAScriptThatWaitsTooLongTimesOut(t *testing.T) {
	s := newScripts(t, 500)
	s.waitingFor("first")
	j := s.waitingFor("second")
	s.now = s.now.Add(s.sandbox.MaxWait)
	if _, err := s.answerer().ExpireWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.reply(j).Answer; got.State != chat.AnswerFailed || got.Problem != chat.ProblemTimedOut {
		t.Errorf("answer %+v", got)
	}
}

// Each server runs one sandbox at a time, so no two sandboxes ever share
// a network (docs/explanation/agent-tools.md): a run waits for a free server of its network
// without holding up a run of another network.
func TestAdmissionGivesEachRunAServerOfItsOwn(t *testing.T) {
	load := func(network string, running bool) sandbox.SandboxLoad {
		return sandbox.SandboxLoad{
			ID: uuid.NewV7(), Running: running, Network: network, Person: uuid.NewV7(), Channel: uuid.NewV7(), Template: uuid.NewV7(),
			Resources: runs.Resources{CPUMillis: 100, MemoryMiB: 64},
		}
	}
	l := sandbox.SandboxLimits{
		Servers: map[string]int{"offline": 2, "internet": 1}, Capacity: runs.Resources{CPUMillis: 4000, MemoryMiB: 4096},
		PerPerson: 9, PerChannel: 9, PerTemplate: 9,
	}
	running, next, after, internet := load("offline", true), load("offline", false), load("offline", false), load("internet", false)
	got := sandbox.Admit([]sandbox.SandboxLoad{running, next, after, internet}, l)
	if !maps.Equal(got.Start, map[uuid.UUID]int{next.ID: 1, internet.ID: 0}) || !maps.Equal(got.Places, map[uuid.UUID]int{after.ID: 1}) {
		t.Errorf("admission %+v", got)
	}
}

// A script runs at once while the model read nothing yet; after a tool
// result (a mail, a file, a page that may steer it) it waits for the
// person's yes, since its arguments and files may leave Aiyori.
func TestAScriptAfterAResultWaitsForThePerson(t *testing.T) {
	s := newScripts(t, 2000)
	s.writer.Rounds = []assistanttest.Round{
		{Calls: []runs.ToolCall{readSkillCall("call-1", map[string]any{"name": "convert"})}},
		{Calls: []runs.ToolCall{runScript("call-2", "the newest mails")}},
	}
	j := s.askIn(s.general, "convert rows.csv")
	s.answer(j)
	if got := s.reply(j).Answer; got.State != chat.AnswerWaiting || got.WaitingFor != chat.WaitingConfirmation || len(s.runs.Started()) != 0 {
		t.Fatalf("answer %+v, %d runs", got, len(s.runs.Started()))
	}
}

// A provider may give the calls of every round the same id (Gemini's have
// none, so rho-llm counts them anew): each script of an answer runs all
// the same, and the model reads its own result.
func TestAScriptRunsWhateverIdTheProviderGaveTheOneBefore(t *testing.T) {
	s := newScripts(t, 2000)
	const id = "call_0_run_skill_script"
	s.writer.Rounds = []assistanttest.Round{
		{Calls: []runs.ToolCall{runScript(id, "rows.csv")}}, {Calls: []runs.ToolCall{runScript(id, "other.csv")}}, {Pieces: []string{"Done."}},
	}
	j := s.askIn(s.general, "convert rows.csv and other.csv")
	s.answer(j)
	s.run()
	s.answer(s.rules.Resumed()[0])
	// After a result the person says yes to the second script.
	c, err := s.rules.Latest(t.Context(), j.ReplyID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.decider().Decide(s.ada, c.ID, c.Call.Hash(), true, false, nil); err != nil {
		t.Fatal(err)
	}
	s.answer(s.rules.Resumed()[0])
	s.box.Result.Output = "converted 7 rows"
	s.run()
	for _, resume := range s.rules.Resumed() {
		s.answer(resume)
	}
	if got := s.reply(j); got.Answer.State != chat.AnswerDone || len(s.box.Specs()) != 2 {
		t.Fatalf("answer %+v after %d runs", got.Answer, len(s.box.Specs()))
	}
	turns := s.writer.Calls()[2].Turns
	if r := turns[1].Results[0]; !strings.Contains(r.Content, "converted 7 rows") {
		t.Errorf("the model read %+v of the second script", r)
	}
}

// A script that writes binary output keeps it, each NUL shown as the
// replacement character.
func TestAScriptsBinaryOutputIsKept(t *testing.T) {
	s := newScripts(t, 2000)
	s.box.Result = sandbox.SandboxResult{Output: "a.csv\x00b.csv"}
	j := s.waitingFor("names")
	s.run()
	s.answer(s.rules.Resumed()[0])
	if r := s.writer.Calls()[1].Turns[0].Results[0]; !strings.Contains(r.Content, "a.csv\uFFFDb.csv") || s.reply(j).Answer.State != chat.AnswerDone {
		t.Errorf("answer %+v, the model read %+v", s.reply(j).Answer, r)
	}
}

// confirmAsked has ada confirm the script j's answer asks her for, if it
// does, and resumes the answer.
func (s *scripts) confirmAsked(j chat.AnswerJob) {
	s.t.Helper()
	c, err := s.rules.Latest(s.t.Context(), j.ReplyID)
	if err != nil || c.Kind != runs.ConfirmationPerson || c.State != runs.ConfirmationPending {
		return
	}
	s.confirm(j)
	s.answer(s.rules.Resumed()[0])
}

// runAll runs the n scripts of j's answer one after the other, each with
// ada's yes where it asks for one.
func (s *scripts) runAll(j chat.AnswerJob, n int) {
	s.t.Helper()
	for range n {
		s.confirmAsked(j)
		s.run()
		for _, resume := range s.rules.Resumed() {
			s.answer(resume)
		}
	}
}

// The audit of a script that waited for its sandbox says who let it run
// all the way: nobody was asked for the first one, a trust rule let the
// second, the person confirmed the third.
func TestAScriptsAuditNamesWhoLetItRun(t *testing.T) {
	for name, tc := range map[string]struct {
		calls   int
		trusted bool
		want    string
	}{
		"nobody was asked": {calls: 1},
		"a trust rule":     {calls: 2, trusted: true, want: "rule:"},
		"the person":       {calls: 2, want: "person"},
	} {
		s := newScripts(t, 2000)
		if tc.trusted {
			s.trust(hooks.ScopePerson, s.adaID, runs.LevelTool, "run_skill_script")
		}
		for i := range tc.calls {
			s.writer.Rounds = append(s.writer.Rounds, assistanttest.Round{Calls: []runs.ToolCall{runScript("call", "rows-"+strconv.Itoa(i)+".csv")}})
			if tc.trusted && i > 0 { // the judge allows the call after a result
				s.writer.Rounds = append(s.writer.Rounds, assistanttest.Round{Pieces: []string{`{"allow":true,"reason":"asked for"}`}})
			}
		}
		j := s.askIn(s.general, "convert the rows")
		s.answer(j)
		s.runAll(j, tc.calls)
		if got := s.reply(j).Answer; got.State != chat.AnswerDone || len(s.box.Specs()) != tc.calls {
			t.Fatalf("%s: answer %+v after %d runs", name, got, len(s.box.Specs()))
		}
		called := entries(s.audit.Entries(), audit.AssistantToolCalled)
		for _, e := range called[len(called)-2:] {
			if by := e.Details["decidedBy"]; !strings.HasPrefix(by, tc.want) || tc.want == "" && by != "" {
				t.Errorf("%s: %s, decided by %q", name, e.Details["outcome"], by)
			}
		}
	}
}
