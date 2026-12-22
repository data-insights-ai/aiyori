// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	chatanswers "github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// resumption is how an answer goes on that a run before began: after the
// decided confirmation it waited for, or, where that is nil, after the
// rounds an attempt that was cut off kept.
type resumption struct {
	confirmation *runs.Confirmation
	progress     progress.Kept
}

// resumable says what a job does with an answer that is open: run it
// (nil, true), resume it (a resumption), or leave it (false). A decided
// confirmation is resumed by the one job that takes it (Take), once, so
// its call runs once whatever runs again:
//   - the job of the decision (j.Confirmation) takes it from a waiting
//     answer whose newest confirmation it is; while the answer still
//     writes and nobody took it, the run that asked has not finished,
//     and the job tries later (ErrNotYet), until the run that asked can
//     no longer be going (StaleAnswerAfter): then it closes the answer;
//   - the answer's job run again after its run asked but could not make
//     the answer wait finds it still writing: it takes the decided
//     confirmation itself, as no answer waits for the decision's job; a
//     pending one ends, and it answers anew;
//   - a job that finds the answer open after it took the confirmation
//     itself, an earlier attempt of its own that was cut off, goes on after
//     what that attempt kept (retaken);
//   - any other job leaves the answer alone.
func (a *Answerer) resumable(ctx context.Context, j chat.AnswerJob, reply chat.MessageView) (*resumption, bool, error) {
	if reply.Answer.State != chat.AnswerWaiting && reply.Answer.State != chat.AnswerWriting {
		return nil, true, nil
	}
	latest, err := a.waits.Confirmations.Latest(ctx, j.ReplyID)
	switch {
	case errors.Is(err, assistant.ErrNotFound):
		if reply.Answer.State == chat.AnswerWaiting {
			// Waiting without a call to wait for: nothing will decide it.
			return nil, false, errors.Join(a.closeQuietly(ctx, reply.ID, Failed(chat.ProblemFailed).Answer), a.forgetLeft(ctx, j))
		}
		return nil, true, nil
	case err != nil:
		return nil, false, err
	}
	if latest.State != runs.ConfirmationConfirmed && latest.State != runs.ConfirmationRefused {
		return a.undecided(ctx, reply, latest)
	}
	by := runs.ResumedByRetry
	if j.Confirmation != (uuid.UUID{}) && latest.ID == j.Confirmation {
		by = runs.ResumedByDecision
	}
	return a.resumeDecided(ctx, j, latest, by, reply)
}

// resumeDecided resumes reply after its decided confirmation exactly once:
// only the job that wins the take runs the call, and a job that runs again
// after its take does not make a call again that began. The
// decision's job waits for the run that asked only as long as that run
// can last (StaleAnswerAfter).
func (a *Answerer) resumeDecided(
	ctx context.Context, j chat.AnswerJob, latest runs.Confirmation, by runs.Resumer, reply chat.MessageView,
) (*resumption, bool, error) {
	switch {
	case latest.ResumedBy == by:
		return a.retaken(ctx, j, latest)
	case latest.ResumedBy != "":
		return nil, false, nil
	case reply.Answer.State == chat.AnswerWaiting && by == runs.ResumedByRetry:
		return nil, false, nil
	case reply.Answer.State == chat.AnswerWriting && by == runs.ResumedByDecision && a.waitedOut(latest):
		return nil, false, a.end(ctx, j, chat.ProblemFailed)
	case reply.Answer.State == chat.AnswerWriting && by == runs.ResumedByDecision:
		return nil, false, runs.ErrNotYet
	}
	return a.take(ctx, latest, by, reply)
}

// undecided is what a job does with an answer whose newest confirmation
// is not decided: a waiting one waits; a writing one, whose run asked
// but could not make it wait, answers anew, ending a pending call.
func (a *Answerer) undecided(ctx context.Context, reply chat.MessageView, latest runs.Confirmation) (*resumption, bool, error) {
	if reply.Answer.State != chat.AnswerWriting {
		return nil, false, nil
	}
	if latest.State == runs.ConfirmationPending {
		if _, err := a.waits.Confirmations.Expire(ctx, latest.ID, a.now()); err != nil {
			return nil, false, err
		}
	}
	return nil, true, nil
}

// take takes c for job by and resumes reply after it, if no other job
// took it first.
func (a *Answerer) take(ctx context.Context, c runs.Confirmation, by runs.Resumer, reply chat.MessageView) (*resumption, bool, error) {
	took, err := a.waits.Confirmations.Take(ctx, c.ID, by, a.now())
	if err != nil || !took {
		return nil, false, err
	}
	if len(c.Turns) == 0 {
		c.Turns = []runs.Turn{{Calls: []runs.ToolCall{c.Call}}}
	}
	p := progress.Kept{
		RunID: reply.ID, RequestedBy: c.Job.RequestedBy, Confirmation: c.ID, Turns: c.Turns, Text: strings.TrimSpace(reply.Markdown), At: a.now(),
	}
	if a.waits.Progress != nil {
		// What the run that asked used, where a crash kept it from its row.
		before, _, err := a.progressOf(ctx, reply.ID)
		if err != nil {
			return nil, false, err
		}
		p.Usage, p.Paid = before.Usage, before.Paid
		// The confirmation holds the rounds no more: a stop or a crash from
		// here on goes on after these.
		if err := a.waits.Progress.KeepProgress(context.WithoutCancel(ctx), p); err != nil {
			return nil, false, err
		}
	}
	return &resumption{confirmation: &c, progress: p}, true, nil
}

// retaken goes on after c, which an attempt of this job took before it was
// cut off: with the call as decided when it did not begin, else after what
// ran. An attempt that kept nothing may have run the call, so the answer
// closes as failed.
func (a *Answerer) retaken(ctx context.Context, j chat.AnswerJob, c runs.Confirmation) (*resumption, bool, error) {
	p, found, err := a.progressOf(ctx, j.ReplyID)
	switch {
	case err != nil:
		return nil, false, err
	case !found || p.Confirmation != c.ID:
		return nil, false, a.end(ctx, j, chat.ProblemFailed)
	case p.Undecided(c.ID):
		c.Turns = p.Turns
		return &resumption{confirmation: &c, progress: p}, true, nil
	}
	return &resumption{progress: p}, true, nil
}

// maxExpired is how many expired confirmations one sweep closes.
const maxExpired = 100

// keepDecided is how long a decided confirmation is kept.
const keepDecided = 30 * 24 * time.Hour

// ExpireWaiting closes the answers whose confirmation nobody answered
// within ConfirmFor, as failed with notConfirmed, or whose script found
// no sandbox within MaxWait, as timedOut, and returns how many;
// it deletes the confirmations decided more than keepDecided ago, drops
// the rounds of those decided longer ago than an answer stays open, and a
// failure there does not keep it from closing answers. The work role's
// sweep runs it.
func (a *Answerer) ExpireWaiting(ctx context.Context) (int, error) {
	if a.waits.Confirmations == nil {
		return 0, nil
	}
	errs := []error{
		a.sweepProgress(ctx),
		a.waits.Confirmations.Prune(ctx, a.now().Add(-keepDecided), a.now().Add(-a.limits.StaleAnswerAfter)),
	}
	expired, err := a.waits.Confirmations.Expired(ctx, a.now(), maxExpired)
	if err != nil {
		return 0, errors.Join(append(errs, err)...)
	}
	closed := 0
	for _, c := range expired {
		if err := a.expire(ctx, c); err != nil {
			errs = append(errs, err)
			continue
		}
		closed++
	}
	return closed, errors.Join(errs...)
}

// expire closes c's answer first, which is safe to do twice, and only
// then marks c expired and finishes the run: an answer never stays
// waiting for a confirmation that no longer waits, and one whose close
// failed is found again by the next sweep.
func (a *Answerer) expire(ctx context.Context, c runs.Confirmation) error {
	ctx = assistant.AsAssistant(ctx, c.Job.AssistantID)
	answer := Failed(chat.ProblemNotConfirmed).Answer
	if c.Kind == runs.ConfirmationSandbox {
		// Its script waited for a sandbox longer than MaxWait.
		answer = Failed(chat.ProblemTimedOut).Answer
	}
	if err := a.closeQuietly(ctx, c.Job.ReplyID, answer); err != nil && !errors.Is(err, chat.ErrNotFound) {
		return err
	}
	pending, err := a.waits.Confirmations.Expire(ctx, c.ID, a.now())
	if err != nil || !pending {
		return err
	}
	return a.finishWaiting(ctx, c, answer)
}

// Stop ends the run of an answer someone stopped (chat.StopAnswer), in the
// work role: its model call and sandbox runs in this process at once
// (Stops), and a run that waits, for the person or a sandbox, by ending
// its confirmation and recording the run as the answer ended. Its
// sandbox runs, queued or running, end canceled first: a script job that
// begins to watch after the stop reads that and runs nothing. A run that
// is going records itself when its call ends; a decided confirmation no
// job took yet is taken, so nothing resumes the answer.
func (a *Answerer) Stop(ctx context.Context, j chatanswers.StopJob) error {
	ctx = assistant.AsAssistant(ctx, j.AssistantID)
	if a.waits.SandboxRuns != nil {
		placings, err := a.waits.SandboxRuns.Cancel(ctx, j.ReplyID, a.waits.Sandbox, a.now())
		if err != nil {
			return err
		}
		sandbox.PlaceAnswers(ctx, a.turn.Chat, placings)
	}
	a.waits.Stops.Stop(j.ReplyID)
	if a.waits.Confirmations == nil {
		return nil
	}
	latest, err := a.waits.Confirmations.Latest(ctx, j.ReplyID)
	switch {
	case errors.Is(err, assistant.ErrNotFound):
		return nil
	case err != nil:
		return err
	}
	var ended bool
	switch {
	case latest.State == runs.ConfirmationPending:
		ended, err = a.waits.Confirmations.Expire(ctx, latest.ID, a.now())
	case latest.ResumedBy == "" && latest.State != runs.ConfirmationExpired:
		ended, err = a.waits.Confirmations.Take(ctx, latest.ID, runs.ResumedByDecision, a.now())
	}
	if err != nil || !ended {
		return err
	}
	return a.finishWaiting(ctx, latest, a.closedAs(ctx, j.ReplyID))
}

// finishWaiting records the run of c's answer, which waited and will not
// go on, as answer says it ended, with what a run that was cut off as it
// asked had used, and audits it.
func (a *Answerer) finishWaiting(ctx context.Context, c runs.Confirmation, answer chat.Answer) error {
	trigger, payer := runs.TriggerOf(c.Job)
	end := a.now()
	run := runs.Run{
		ID: c.Job.ReplyID, AssistantID: c.Job.AssistantID, ChannelID: c.Job.ChannelID, MessageID: c.Job.MessageID,
		RequestedBy: c.Job.RequestedBy, Trigger: trigger, Payer: payer, State: answer.State, Problem: answer.Problem, FinishedAt: &end,
	}
	j := c.Job
	j.Confirmation = c.ID
	p, err := a.left(ctx, j)
	if err != nil {
		return err
	}
	stored := run
	stored.Payer = ""
	if err := a.record(ctx, stored, p); err != nil {
		return err
	}
	if p.RunID != (uuid.UUID{}) {
		a.over(ctx, p.RunID, p.Confirmation)
	}
	run.Usage = p.Usage
	a.turn.Audit.Record(ctx, answeredEntry(run))
	return nil
}

// waitedOut reports whether c was decided longer ago than its answer's
// run can last: the run that asked is gone, and the answer will not wait.
func (a *Answerer) waitedOut(c runs.Confirmation) bool {
	return c.DecidedAt != nil && a.now().Sub(*c.DecidedAt) > a.limits.StaleAnswerAfter
}

// dropTurns drops the rounds kept with j's decided confirmation when the
// answer it would resume is closed already: taking it keeps any job from
// resuming the answer, and the answer's text is no longer kept for it.
func (a *Answerer) dropTurns(ctx context.Context, j chat.AnswerJob) error {
	if a.waits.Confirmations == nil || j.Confirmation == (uuid.UUID{}) {
		return nil
	}
	took, err := a.waits.Confirmations.Take(ctx, j.Confirmation, runs.ResumedByDecision, a.now())
	if err != nil || !took {
		return err
	}
	// The answer closed while its run waited (someone stopped it, say):
	// no job goes on with the run, so this one records how it ended.
	c, err := a.waits.Confirmations.Latest(ctx, j.ReplyID)
	if err != nil || c.ID != j.Confirmation {
		return err
	}
	return a.finishWaiting(ctx, c, a.closedAs(ctx, j.ReplyID))
}

// answerSkillScopes are the skill scopes of an answer's run: a
// follow-up's are those of the run that set it, as its hooks' are.
func answerSkillScopes(j chat.AnswerJob, run runs.Run) runs.SkillScopes {
	s := tools.SkillScopesOf(run)
	if j.Wake != nil {
		hs := runs.HookScopeOf(j)
		s.ChannelID, s.PersonID = hs.ChannelID, hs.PersonID
	}
	return s
}
