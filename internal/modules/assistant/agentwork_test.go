// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

func reportStep(id, step string) runs.ToolCall {
	return runs.ToolCall{ID: id, Name: runs.ProgressTool, Input: map[string]any{"step": step}}
}

func question(id, text string) runs.ToolCall {
	return runs.ToolCall{ID: id, Name: runs.AskTool, Input: map[string]any{"question": text}}
}

// The run shows what it does on its answer: the steps it reports in its
// own words and the tools it uses, in order.
func TestTheRunShowsItsStepsOnTheAnswer(t *testing.T) {
	a := newAnswers(t)
	j := a.askIn(a.general, "please react")
	a.writer.Rounds = []assistanttest.Round{
		{Calls: []runs.ToolCall{reportStep("p1", "  Looking at the message ")}},
		{Calls: []runs.ToolCall{{ID: "r1", Name: "react", Input: map[string]any{"message": j.MessageID.String(), "emoji": "👍"}}}},
		{Pieces: []string{"Done."}},
	}
	call := a.firstCall(j)
	if !offers(call, runs.ProgressTool) || !offers(call, runs.AskTool) {
		t.Fatal("an answer someone asked for is not offered the tools of long work")
	}
	got := a.reply(j).Answer
	if got.State != chat.AnswerDone || len(got.Steps) != 2 || got.Steps[0].Text != "Looking at the message" || got.Steps[1].Tool != "react" {
		t.Errorf("answer %+v", got)
	}
}

// A question waits for the person who asked like a confirmation; their
// answer is what the model reads, as data, and a decline tells it so.
func TestAQuestionWaitsForThePersonsAnswer(t *testing.T) {
	a := newAnswers(t)
	j := a.askIn(a.general, "convert the report")
	a.writer.Rounds = []assistanttest.Round{
		{Pieces: []string{"One question."}, Calls: []runs.ToolCall{question("q1", "PDF or Word?")}}, {Pieces: []string{"PDF it is."}},
	}
	a.answer(j)
	if got := a.reply(j).Answer; got.State != chat.AnswerWaiting || got.WaitingFor != chat.WaitingConfirmation {
		t.Fatalf("answer %+v", got)
	}
	c, err := a.rules.Latest(t.Context(), j.ReplyID)
	if err != nil || c.Call.Name != runs.AskTool || c.Call.Input["question"] != "PDF or Word?" {
		t.Fatalf("confirmation %+v, %v", c, err)
	}
	if _, err := a.decider().Decide(a.ada, c.ID, c.Call.Hash(), true, false, nil); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("a question confirmed without an answer: %v", err)
	}
	other, _ := a.member()
	if _, err := a.decider().Answer(other, c.ID, c.Call.Hash(), "Word"); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("someone else answered: %v", err)
	}
	if _, err := a.decider().Answer(a.ada, c.ID, c.Call.Hash(), strings.Repeat("x", runs.MaxReply+1)); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("an answer too long: %v", err)
	}
	if _, err := a.decider().Answer(a.ada, c.ID, c.Call.Hash(), " PDF, please "); err != nil {
		t.Fatal(err)
	}
	a.answer(a.rules.Resumed()[0])
	if got := a.reply(j); got.Answer.State != chat.AnswerDone || !strings.Contains(got.Markdown, "PDF it is.") {
		t.Fatalf("answer %+v %q", got.Answer, got.Markdown)
	}
	turns := a.writer.Calls()[1].Turns
	if r := turns[len(turns)-1].Results[0]; r.Content != `{"answer":"PDF, please"}` || r.IsError {
		t.Errorf("the model read %+v", r)
	}
	if d, _ := a.rules.Latest(t.Context(), j.ReplyID); d.Answer != "PDF, please" {
		t.Errorf("the answer kept %q", d.Answer)
	}

	b := newAnswers(t)
	k := b.askIn(b.general, "convert the report")
	b.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{question("q1", "PDF or Word?")}}, {Pieces: []string{"Then not."}}}
	b.answer(k)
	d, _ := b.rules.Latest(t.Context(), k.ReplyID)
	if _, err := b.decider().Decide(b.ada, d.ID, d.Call.Hash(), false, false, nil); err != nil {
		t.Fatal(err)
	}
	b.answer(b.rules.Resumed()[0])
	if r := b.writer.Calls()[1].Turns[0].Results[0]; !strings.Contains(r.Content, "declined") || !r.IsError {
		t.Errorf("the model read %+v of a declined question", r)
	}
}

// Canceling an answer that waits for the person ends its wait and
// records its run as canceled; nothing resumes it.
func TestCancelingAWaitingAnswerEndsItsRun(t *testing.T) {
	a := newAnswers(t)
	j := a.askIn(a.general, "convert the report")
	a.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{question("q1", "PDF or Word?")}}}
	a.answer(j)
	service := assistant.NewService(a.store, a.identities, a.models, a.billing, assistant.WithAudit(a.audit), assistant.WithAnswerStopper(a.chats))
	if err := service.CancelAnswer(a.ada, j.ReplyID); err != nil {
		t.Fatal(err)
	}
	stops := a.chatStore.Stops()
	if len(stops) != 1 {
		t.Fatalf("%d stop jobs", len(stops))
	}
	if err := a.answerer().Stop(t.Context(), stops[0]); err != nil {
		t.Fatal(err)
	}
	c, _ := a.rules.Latest(t.Context(), j.ReplyID)
	run, _ := a.runs.Recorded(j.ReplyID)
	if c.State != runs.ConfirmationExpired || run.State != chat.AnswerFailed || run.Problem != chat.ProblemCanceled || run.FinishedAt == nil {
		t.Errorf("confirmation %s, run %+v", c.State, run)
	}
	if e, ok := lastEntry(a.audit.Entries(), audit.AssistantAnswerStopped); !ok || e.Actor != a.adaID || e.Details["how"] != "canceled" {
		t.Errorf("audit %+v", e)
	}
	if e, ok := lastEntry(a.audit.Entries(), audit.AssistantAnswered); !ok || e.Details["problem"] != "canceled" && e.Outcome != audit.OutcomeFailure {
		t.Errorf("answered %+v", e)
	}
	if err := service.CancelAnswer(a.ada, j.ReplyID); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a second cancel: %v", err)
	}
	if err := a.answerer().Stop(t.Context(), stops[0]); err != nil {
		t.Errorf("the stop job run again: %v", err)
	}
}

// Taking an answer over stops its model call at once and hands the state
// to the person: the steps stay, and the run records it.
func TestTakingOverStopsTheModelCallAtOnce(t *testing.T) {
	a := newAnswers(t)
	a.stops = admission.NewStops()
	j := a.askIn(a.general, "convert the report")
	service := assistant.NewService(a.store, a.identities, a.models, a.billing, assistant.WithAudit(a.audit), assistant.WithAnswerStopper(a.chats))
	var handover assistant.Handover
	a.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{reportStep("p1", "Converting")}}, {Pieces: []string{"Half ", "way"}}}
	a.writer.OnCall = func(c runs.Call) error {
		if len(c.Turns) == 0 {
			return nil
		}
		var err error
		if handover, err = service.TakeOverAnswer(a.ada, j.ReplyID); err != nil {
			return err
		}
		for _, s := range a.chatStore.Stops() {
			if err := a.answerer().Stop(context.WithoutCancel(t.Context()), s); err != nil {
				return err
			}
		}
		return nil
	}
	a.answer(j)
	got := a.reply(j).Answer
	if got.Problem != chat.ProblemTakenOver || got.StoppedBy != a.adaID || len(handover.Answer.Answer.Steps) != 1 {
		t.Errorf("answer %+v, handover steps %+v", got, handover.Answer.Answer.Steps)
	}
	if run, _ := a.runs.Recorded(j.ReplyID); run.Problem != chat.ProblemTakenOver {
		t.Errorf("run %+v", run)
	}
	if strings.Contains(a.reply(j).Markdown, "way") {
		t.Error("the model call went on after the take-over")
	}
}

// A script's result files come back on the answer, as the call named
// them, and the model reads their ids; a file it did not write is left
// out and said so.
func TestAScriptsResultFilesArriveOnTheAnswer(t *testing.T) {
	s := newScripts(t, 2000)
	out := &outputRun{assistant: s.helper.ID, kind: sandbox.SandboxScript, names: []string{"report.csv", "missing.txt"}}
	s.runner = sandbox.NewScriptRunner(sandbox.ScriptRunnerPorts{
		Runs: s.runs, Sandbox: s.box, Skills: s.skills, Chat: s.chats, Inputs: s.inputs, Audit: s.audit,
		Outputs: sender{sandbox.NewRunOutputs(out, s.identities, s.chats)},
	}, s.sandbox)
	s.box.Result.Files = []runs.SandboxFile{
		{Path: "/tmp/output/report.csv", Content: []byte("a,b\n1,2\n")}, {Path: "/tmp/output/other.txt", Content: []byte("no")},
	}
	call := runScript("call-1", "rows.csv")
	call.Input["outputs"] = []any{"report.csv", "missing.txt"}
	s.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{call}}, {Pieces: []string{"Here it is."}}}
	j := s.askIn(s.general, "convert rows.csv")
	out.reply = j.ReplyID
	s.answer(j)
	s.run()
	spec := s.box.Specs()[0]
	if !slices.Equal(spec.Collect, []string{"/tmp/output/report.csv", "/tmp/output/missing.txt"}) || spec.Env[sandbox.EnvOutput] != sandbox.OutputDir {
		t.Errorf("spec %+v", spec)
	}
	for _, resume := range s.rules.Resumed() {
		s.answer(resume)
	}
	got := s.reply(j)
	if len(got.Attachments) != 1 || got.Attachments[0].Name != "report.csv" || got.Answer.State != chat.AnswerDone {
		t.Fatalf("answer %+v with %+v", got.Answer, got.Attachments)
	}
	r := s.writer.Calls()[1].Turns[0].Results[0]
	if !strings.Contains(r.Content, got.Attachments[0].ID.String()) || !strings.Contains(r.Content, "Not every result file") {
		t.Errorf("the model read %s", r.Content)
	}

	bad := runScript("call-2")
	bad.Input["outputs"] = []any{"../etc/passwd"}
	s.writer.Rounds = append(s.writer.Rounds, assistanttest.Round{Calls: []runs.ToolCall{bad}}, assistanttest.Round{Pieces: []string{"No."}})
	k := s.askIn(s.general, "again")
	s.answer(k)
	calls := s.writer.Calls()
	if r := calls[len(calls)-1].Turns[0].Results[0]; !r.IsError {
		t.Errorf("a result file outside the output folder: %+v", r)
	}
}

// Stopping an answer whose script runs ends its sandbox at once; the run
// ends as canceled and nothing resumes the answer.
func TestStoppingEndsARunningSandbox(t *testing.T) {
	s := newScripts(t, 2000)
	stops := admission.NewStops()
	s.runner = sandbox.NewScriptRunner(sandbox.ScriptRunnerPorts{
		Runs: s.runs, Sandbox: s.box, Skills: s.skills, Chat: s.chats, Inputs: s.inputs, Audit: s.audit, Stops: stops,
	}, s.sandbox)
	j := s.waitingFor("convert")
	s.box.OnRun = func(ctx context.Context) error {
		if _, err := s.chats.StopAnswer(s.ada, j.ReplyID, chat.ProblemCanceled); err != nil {
			return err
		}
		stops.Stop(j.ReplyID)
		return ctx.Err()
	}
	s.run()
	if e, ok := lastEntry(s.audit.Entries(), audit.SkillScriptRun); !ok || e.Details["ended"] != string(sandbox.SandboxCanceled) {
		t.Errorf("audit %+v", e)
	}
	// The ended run decides its confirmation; the job it enqueues finds the
	// answer stopped, goes no further and records the run.
	for _, resume := range s.rules.Resumed() {
		s.answer(resume)
	}
	if run, _ := s.rig.runs.Recorded(j.ReplyID); run.Problem != chat.ProblemCanceled || run.FinishedAt == nil {
		t.Errorf("run %+v", run)
	}
	if n := len(s.writer.Calls()); n != 1 {
		t.Errorf("the model was called %d times", n)
	}
}

// stoppingRuns stops the answer the first time a run is read: the stop
// lands after admission started the run and before its job watches it.
type stoppingRuns struct {
	*assistanttest.Sandboxes
	stop func()
}

func (r *stoppingRuns) Run(ctx context.Context, id uuid.UUID) (sandbox.SandboxRun, error) {
	run, err := r.Sandboxes.Run(ctx, id)
	if r.stop != nil {
		stop := r.stop
		r.stop = nil
		stop()
	}
	return run, err
}

// A stop that comes after admission started a script but before its job
// watches the answer still keeps the script from running.
func TestAStopBeforeTheScriptsJobKeepsItFromRunning(t *testing.T) {
	s := newScripts(t, 2000)
	stops := admission.NewStops()
	s.stops = stops
	runs := &stoppingRuns{Sandboxes: s.runs}
	s.runner = sandbox.NewScriptRunner(sandbox.ScriptRunnerPorts{
		Runs: runs, Sandbox: s.box, Skills: s.skills, Chat: s.chats, Inputs: s.inputs, Audit: s.audit, Stops: stops,
	}, s.sandbox)
	j := s.waitingFor("convert")
	runs.stop = func() {
		if _, err := s.chats.StopAnswer(s.ada, j.ReplyID, chat.ProblemCanceled); err != nil {
			t.Fatal(err)
		}
		for _, job := range s.chatStore.Stops() {
			if err := s.answerer().Stop(t.Context(), job); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.run()
	if specs := s.box.Specs(); len(specs) != 0 {
		t.Errorf("the script ran: %+v", specs)
	}
	if run, _ := s.rig.runs.Recorded(j.ReplyID); run.Problem != chat.ProblemCanceled || run.FinishedAt == nil {
		t.Errorf("run %+v", run)
	}
	if resumed := s.rules.Resumed(); len(resumed) != 0 {
		t.Errorf("the answer was resumed: %+v", resumed)
	}
}

// A key limited to other channels finds no answer to cancel or take over.
func TestAKeyOfOtherChannelsStopsNoAnswer(t *testing.T) {
	a := newAnswers(t)
	j := a.askIn(a.general, "convert the report")
	service := assistant.NewService(a.store, a.identities, a.models, a.billing, assistant.WithAudit(a.audit), assistant.WithAnswerStopper(a.chats))
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: a.adaID, Role: identity.RoleMember, Channels: []uuid.UUID{uuid.NewV7()}})
	if err := service.CancelAnswer(key, j.ReplyID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("cancel: %v", err)
	}
	if _, err := service.TakeOverAnswer(key, j.ReplyID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("take over: %v", err)
	}
	if _, ok := lastEntry(a.audit.Entries(), audit.AssistantAnswerStopped); ok {
		t.Error("a stop that did not happen was audited")
	}
}
