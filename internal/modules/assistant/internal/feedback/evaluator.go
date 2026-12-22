// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feedback

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Evaluator answers the evaluations serve started, in the work role, which
// alone calls the providers (docs/adr/0013-egress.md): each side answers
// each question once, as a run of trigger evaluation that billing charges
// to the assistant's owner, and the answer is stored with the run. The
// runs stay out of the hourly run limit: the service limits evaluations
// as a whole (assistant.Limits.EvaluationsPerHour). A retried job answers only what is missing. Each answer tells whoever
// manages the assistant.
type Evaluator struct {
	store        EvaluationStore
	open         OpenRuns
	people       People
	runs         runs.Runs
	billing      runs.Billing
	writer       runs.Writer
	models       assistant.Models
	instructions Instructions
	limits       runs.Limits
	log          *slog.Logger
	now          func() time.Time
}

// EvaluatorPorts are what an Evaluator works on.
type EvaluatorPorts struct {
	Store   EvaluationStore
	Open    OpenRuns
	People  People
	Runs    runs.Runs
	Billing runs.Billing
	Writer  runs.Writer
	Models  assistant.Models
	// Instructions are the organization's, which every evaluation answers
	// with as the chat would.
	Instructions Instructions
	// Log takes what fails after a model was called; nil discards it.
	Log *slog.Logger
	// Now is the clock, time.Now when nil; tests set it.
	Now func() time.Time
}

// NewEvaluator returns the worker on its ports within limits: an answer's
// tokens and time are those of any run.
func NewEvaluator(p EvaluatorPorts, limits runs.Limits) *Evaluator {
	e := &Evaluator{
		store: p.Store, open: p.Open, people: p.People, runs: p.Runs, billing: p.Billing, writer: p.Writer,
		models: p.Models, instructions: p.Instructions, limits: limits, log: p.Log, now: p.Now,
	}
	if e.log == nil {
		e.log = slog.New(slog.DiscardHandler)
	}
	if e.now == nil {
		e.now = time.Now
	}
	return e
}

// Timeout is how long a job may take: every answer of the largest set.
func (e *Evaluator) Timeout() time.Duration {
	return 2 * maxQuestions * (e.limits.RunTimeout + 10*time.Second)
}

// Evaluate answers what an evaluation still misses and closes it done.
// One deleted or closed is left alone; an error is the infrastructure's,
// and the job tries again, ErrInterrupted when a stop of the work role
// cut it off.
func (e *Evaluator) Evaluate(ctx context.Context, id uuid.UUID) error {
	err := e.evaluate(ctx, id)
	if err != nil && errors.Is(ctx.Err(), context.Canceled) {
		return errors.Join(runs.ErrInterrupted, err)
	}
	return err
}

func (e *Evaluator) evaluate(ctx context.Context, id uuid.UUID) error {
	ev, err := e.store.Evaluation(ctx, id)
	if errors.Is(err, assistant.ErrNotFound) {
		return nil
	}
	if err != nil || ev.State != StateRunning {
		return err
	}
	account, err := e.people.AssistantAccount(ctx, ev.AssistantID)
	if err != nil {
		return err
	}
	answered := map[[2]int]bool{}
	for _, a := range ev.Answers {
		answered[[2]int{a.Question, a.Side}] = true
	}
	for q := range ev.Questions {
		for side := range 2 {
			if answered[[2]int{q, side}] {
				continue
			}
			if err := e.answer(ctx, ev, account, q, side); err != nil {
				return err
			}
		}
	}
	return e.finish(ctx, ev, StateDone)
}

// staleAfter is how long past its time an evaluation run still writing is
// taken as lost: its job stopped or crashed while it was answered.
const staleAfter = time.Minute

// CloseStale fails the evaluation runs still writing well past their
// time and returns how many; the job, if it runs again, answers their
// questions with new runs. What such a call used is the provider's
// to bill, as with any answer lost with its process.
func (e *Evaluator) CloseStale(ctx context.Context) (int, error) {
	ids, err := e.open.OpenEvaluationRuns(ctx, e.now().Add(-e.limits.RunTimeout-staleAfter))
	if err != nil {
		return 0, err
	}
	closed := 0
	for _, id := range ids {
		end := e.now()
		run := runs.Run{ID: id, State: chat.AnswerFailed, Problem: chat.ProblemTimedOut, FinishedAt: &end}
		if err := e.runs.FinishRun(ctx, run); err != nil {
			return closed, err
		}
		closed++
	}
	return closed, nil
}

// Abandon closes an evaluation whose job will not run again as failed,
// with the answers it has.
func (e *Evaluator) Abandon(ctx context.Context, id uuid.UUID) error {
	ev, err := e.store.Evaluation(ctx, id)
	if errors.Is(err, assistant.ErrNotFound) {
		return nil
	}
	if err != nil || ev.State != StateRunning {
		return err
	}
	return e.finish(ctx, ev, StateFailed)
}

func (e *Evaluator) finish(ctx context.Context, ev Evaluation, state State) error {
	change, err := evaluationEvent(ctx, e.people, ev)
	if err != nil {
		return err
	}
	return e.store.FinishEvaluation(ctx, ev.ID, state, e.now(), change)
}

// answer has one side answer one question and stores it, recorded as a
// run, so the result shows why a side did not answer.
func (e *Evaluator) answer(ctx context.Context, ev Evaluation, account identity.User, q, side int) error {
	// A job whose time ran out starts no more calls; the next attempt
	// answers what is missing.
	if err := ctx.Err(); err != nil {
		return err
	}
	s := ev.Sides[side]
	run := runOf(ev, account, s, e.now())
	// Evaluations are limited as a whole (Limits.EvaluationsPerHour, one
	// running per assistant), so no hourly run limit refuses one of its
	// answers.
	if _, err := e.runs.StartRun(ctx, run, math.MaxInt); err != nil {
		return err
	}
	text, out, charge := e.call(ctx, account, run, s, ev.ID, ev.Questions[q])
	end := e.now()
	run.State, run.Problem, run.Usage, run.FinishedAt = out.State, out.Problem, out.usage, &end
	run.KeyID, run.KeyScope, run.Provider = charge.KeyID, charge.KeyScope, s.Settings.Provider
	if charge.Payer != "" {
		run.Payer = charge.Payer
	}
	// What the call used is recorded and settled even when the job's time
	// ran out during it.
	cutOff := ctx.Err()
	ctx = context.WithoutCancel(ctx)
	if err := e.runs.FinishRun(ctx, run); err != nil {
		return err
	}
	if out.usage.CostUSD > 0 {
		e.billing.Settle(ctx, charge, out.usage.CostUSD)
	}
	if cutOff != nil {
		// The job's end cut the side off, which says nothing of the side:
		// the job answers the question when it runs again.
		return cutOff
	}
	return e.save(ctx, ev, Answer{Question: q, Side: side, Text: text, State: out.State, Problem: out.Problem}, run.ID)
}

// save stores one answer and tells whoever manages the assistant.
func (e *Evaluator) save(ctx context.Context, ev Evaluation, a Answer, runID uuid.UUID) error {
	change, err := evaluationEvent(ctx, e.people, ev)
	if err != nil {
		return err
	}
	return e.store.SaveAnswer(ctx, ev.ID, a, runID, change)
}

// runOf is the run of one answer: the owner asked for it and pays it, the
// organization for its own assistant, which then stands as who asked, as
// an observer does, so it counts against no person's limit.
func runOf(ev Evaluation, account identity.User, s Side, at time.Time) runs.Run {
	run := runs.Run{
		ID: uuid.NewV7(), AssistantID: ev.AssistantID, RequestedBy: account.ID, Trigger: runs.TriggerEvaluation,
		Payer: runs.PayerOrganization, State: chat.AnswerWriting, StartedAt: at, AssistantVersion: s.Version,
	}
	if account.OwnerID != nil {
		run.RequestedBy, run.Payer = *account.OwnerID, runs.PayerPersonal
	}
	return run
}

// outcome is how one answer ended and what it used.
type outcome struct {
	State   chat.AnswerState
	Problem chat.AnswerProblem
	usage   runs.Usage
}

func refused(p chat.AnswerProblem) outcome {
	return outcome{State: chat.AnswerFailed, Problem: p}
}

// call charges and makes the model call of one answer within the run's
// time; what refuses it is the answer's problem.
func (e *Evaluator) call(
	ctx context.Context, account identity.User, run runs.Run, s Side, evaluationID uuid.UUID, question string,
) (string, outcome, runs.Charge) {
	if account.Disabled {
		return "", refused(chat.ProblemDisabled), runs.Charge{}
	}
	model, ok := e.models.Catalog().Model(s.Settings.Provider, s.Settings.Model)
	if !ok {
		return "", refused(chat.ProblemFailed), runs.Charge{}
	}
	charge, problem, err := e.billing.Charge(ctx, runs.Bill{
		Trigger: runs.TriggerEvaluation, PersonID: run.RequestedBy, Organization: account.OwnerID == nil,
		Provider: s.Settings.Provider, Priced: model.Priced, At: run.StartedAt,
	})
	switch {
	case err != nil:
		return "", refused(chat.ProblemFailed), runs.Charge{}
	case problem != "":
		return "", refused(problem), charge
	}
	org, err := e.instructions.OrganizationInstructions(ctx)
	if err != nil {
		return "", refused(chat.ProblemFailed), charge
	}
	c := EvaluationCall(account.DisplayName, s.Settings, org, EvaluationAsk{
		EvaluationID: evaluationID, AskerID: run.RequestedBy, Question: question, At: run.StartedAt,
	}, e.limits.MaxOutputTokens)
	c.Secret = charge.Secret
	runCtx, cancel := context.WithTimeout(ctx, e.limits.RunTimeout)
	defer cancel()
	text, usage, err := e.stream(runCtx, c)
	out := outcome{State: chat.AnswerDone, usage: usage}
	switch {
	case err != nil:
		out.State, out.Problem = chat.AnswerFailed, assistant.ProblemOf(runCtx, err)
		e.log.LogAttrs(ctx, slog.LevelWarn, "answer an evaluation's question", slog.String("run", run.ID.String()), slog.Any("error", err))
	case strings.TrimSpace(text) == "":
		out.State, out.Problem = chat.AnswerFailed, chat.ProblemFailed
	case usage.CutOff:
		out.Problem = chat.ProblemCutOff
	}
	return text, out, charge
}

// stream reads the whole answer: an evaluation shows it once it is done.
// A call stopped before it reported its usage is counted at its estimate.
func (e *Evaluator) stream(ctx context.Context, c runs.Call) (string, runs.Usage, error) {
	var text strings.Builder
	var usage *runs.Usage
	for d, err := range e.writer.Stream(ctx, c) {
		if d.Usage != nil {
			usage = d.Usage
		}
		if err != nil {
			return text.String(), e.used(c, text.String(), usage), err
		}
		text.WriteString(d.Text)
	}
	return text.String(), e.used(c, text.String(), usage), nil
}

func (e *Evaluator) used(c runs.Call, text string, reported *runs.Usage) runs.Usage {
	if reported != nil {
		return *reported
	}
	return e.writer.Estimate(c, text)
}
