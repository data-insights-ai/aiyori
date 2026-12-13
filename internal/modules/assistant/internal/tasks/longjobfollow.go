// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks

import (
	"context"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// LongJobStore keeps the long jobs of connectors; *Service is
// one. None of it checks a caller: the work role follows the jobs.
type LongJobStore interface {
	LongJob(ctx context.Context, id uuid.UUID) (AssistantTask, error)
	LongJobProgress(ctx context.Context, id uuid.UUID, line string) error
	EndLongJob(ctx context.Context, id uuid.UUID) error
	LongJobsBefore(ctx context.Context, before time.Time, after LongJobCursor, limit int) ([]AssistantTask, error)
}

// AnswerWriter reads and writes an assistant's answer as the assistant in
// ctx; *chat.Service is one.
type AnswerWriter interface {
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	WriteAnswer(ctx context.Context, replyID uuid.UUID, text string, a chat.Answer) error
}

// LongJobs follows the long jobs of connectors (MCP tasks) in the work
// role: each turn of a job's queue asks the server once for its status
// with the credentials of the run's side, writes the progress into the
// answer that shows it, and when the job is done posts its result there,
// through the run's rules after a call (Hooks), as a call's result. A
// job someone canceled, whose answer was deleted or closed, or that
// runs past MaxAge is canceled at its server.
type LongJobs struct {
	store   LongJobStore
	conns   runs.Connectors
	callers runs.Callers
	chat    AnswerWriter
	hooks   runs.Hooks
	audit   assistant.Audit
	maxAge  time.Duration
	now     func() time.Time
}

// LongJobPorts are the ports LongJobs works on.
type LongJobPorts struct {
	Store      LongJobStore
	Connectors runs.Connectors
	Chat       AnswerWriter
	// Callers rebuild the person who started a job with the API key they
	// asked with, so a revoked key or one that may not read connectors
	// ends it (ADR 0009); nil checks nothing (tests).
	Callers runs.Callers
	// Hooks are the rules a result passes; nil passes it as it is (tests).
	Hooks runs.Hooks
	// Audit records each result; nil records nothing.
	Audit assistant.Audit
	// MaxAge is how long a job is followed; DefaultLongJobAge when zero.
	MaxAge time.Duration
	Now    func() time.Time
}

// DefaultLongJobAge is how long a long job is followed before it is
// canceled: MCP tasks are for jobs of minutes to hours.
const DefaultLongJobAge = 24 * time.Hour

// defaultPoll is how soon a server is asked again that gave no interval,
// or did not answer.
const defaultPoll = 10 * time.Second

// NewLongJobs returns the follower on its ports.
func NewLongJobs(p LongJobPorts) *LongJobs {
	f := &LongJobs{store: p.Store, conns: p.Connectors, callers: p.Callers, chat: p.Chat, hooks: p.Hooks, audit: p.Audit, maxAge: p.MaxAge, now: p.Now}
	if f.hooks == nil {
		f.hooks = runs.NoHooks{}
	}
	if f.audit == nil {
		f.audit = assistant.NoAudit{}
	}
	if f.maxAge <= 0 {
		f.maxAge = DefaultLongJobAge
	}
	if f.now == nil {
		f.now = time.Now
	}
	return f
}

// Follow asks once for a long job's status and moves its answer on. again
// is when to ask next, zero once the job ended (or was gone already).
// An error is the infrastructure's, for the queue to retry.
func (f *LongJobs) Follow(ctx context.Context, id uuid.UUID) (again time.Duration, err error) {
	t, err := f.store.LongJob(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	ctx = assistant.AsAssistant(ctx, t.AssistantID)
	scope := longJobScope(t)
	switch open, err := f.answerOpen(ctx, t); {
	case err != nil:
		return 0, err
	case !open || !f.askerMay(ctx, t):
		return 0, f.end(ctx, t, true, chat.ProblemNoAccess)
	case t.Canceled:
		return 0, f.end(ctx, t, true, chat.ProblemCanceled)
	case f.now().Sub(t.CreatedAt) > f.maxAge:
		return 0, f.end(ctx, t, true, chat.ProblemTimedOut)
	}
	st, err := f.conns.TaskStatus(ctx, scope, t.ServerID, t.RemoteID)
	if err != nil {
		return defaultPoll, nil // the server may answer later; MaxAge ends it
	}
	switch st.Status {
	case connectors.TaskCompleted:
		return 0, f.complete(ctx, t)
	case connectors.TaskFailed:
		return 0, f.end(ctx, t, false, chat.ProblemFailed)
	case connectors.TaskCanceled:
		return 0, f.end(ctx, t, false, chat.ProblemCanceled)
	}
	if ended, err := f.progress(ctx, t, st.Message); ended || err != nil {
		return 0, err
	}
	if st.PollEvery <= 0 {
		return defaultPoll, nil
	}
	return st.PollEvery, nil
}

// Abandon ends a job whose queue gave up on it: its server cancels it and
// its answer fails.
func (f *LongJobs) Abandon(ctx context.Context, id uuid.UUID) error {
	t, err := f.store.LongJob(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	problem := chat.ProblemFailed
	if t.Canceled {
		problem = chat.ProblemCanceled
	}
	return f.end(assistant.AsAssistant(ctx, t.AssistantID), t, true, problem)
}

// askerMay says the person who started t may still follow it with the
// key they asked with: not revoked, and one that reads connectors.
func (f *LongJobs) askerMay(ctx context.Context, t AssistantTask) bool {
	if f.callers == nil || t.KeyID == (uuid.UUID{}) {
		return true
	}
	p, err := f.callers.PrincipalOf(ctx, t.UserID, t.KeyID)
	if err == nil {
		_, err = p.Doing(identity.ScopeConnectorRead)
	}
	return err == nil
}

// answerOpen says the job's answer still shows it: the assistant reads
// it, it is not deleted, and nothing closed it. Each turn asks, so an
// answer deleted while the server stays silent still ends the job.
func (f *LongJobs) answerOpen(ctx context.Context, t AssistantTask) (bool, error) {
	m, err := f.chat.Message(ctx, t.ReplyID)
	if answerGone(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !m.Deleted() && m.Answer.Open(), nil
}

// Bounds of one sweep: it reads the long jobs a page at a time, live ones
// among them, so an orphan behind many running jobs is reached too, and
// looks at maxSwept at most; the next sweep, a minute later, starts over.
const (
	sweepPage = 200
	maxSwept  = 10000
)

// LongJobsBefore lists the long jobs kept since before a time, by id with
// the reply showing each, for the sweep to end those whose queue lost
// them (tasks/jobs.LongJobSweeper): every page, oldest first, up to maxSwept.
func (f *LongJobs) LongJobsBefore(ctx context.Context, before time.Time) (map[uuid.UUID]uuid.UUID, error) {
	out := map[uuid.UUID]uuid.UUID{}
	after := LongJobCursor{}
	for len(out) < maxSwept {
		page, err := f.store.LongJobsBefore(ctx, before, after, min(sweepPage, maxSwept-len(out)))
		if err != nil {
			return nil, err
		}
		for _, t := range page {
			out[t.ID] = t.ReplyID
		}
		if len(page) < sweepPage {
			break
		}
		after = CursorOf(page[len(page)-1])
	}
	return out, nil
}

// complete posts the job's result into its answer, through the rules of
// the run's side, and ends the job.
func (f *LongJobs) complete(ctx context.Context, t AssistantTask) error {
	scope := longJobScope(t)
	res, err := f.conns.TaskResult(ctx, scope, t.ServerID, t.RemoteID)
	if err != nil {
		return err
	}
	server, remote, _ := strings.Cut(t.Tool, "__")
	chain, err := f.hooks.Chain(ctx, scope)
	if err != nil {
		return err
	}
	text := ""
	if hc, denied := runs.LongJobCall(chain, t.Tool); !denied {
		texts, _ := chain.Response(hc, res.Texts)
		// A connector's result is text from outside: it mentions nobody,
		// also as chat cuts it (mentions.Settled).
		text = mentions.Settled(mentions.Escape(strings.Join(texts, "\n\n")), func(s mentions.Set) bool {
			return len(s.People) == 0 && len(s.Groups) == 0 && s.Broadcast == ""
		})
	}
	answer := chat.Answer{State: chat.AnswerDone}
	if res.IsError || text == "" {
		answer = assistant.FailedAnswer(chat.ProblemFailed)
	}
	outcome := audit.OutcomeSuccess
	if answer.State == chat.AnswerFailed {
		outcome = audit.OutcomeFailure
	}
	// It names no run (audit.Run): the job outlasts the run that started
	// it, whose entry of the call names who asked as the api granted it.
	f.audit.Record(ctx, audit.Entry{
		Action: audit.ConnectorCalled, Target: "connector-servers/" + t.ServerID.String(), Actor: t.AssistantID, Outcome: outcome,
		Details: map[string]string{
			"requestedBy": t.UserID.String(), "channel": t.ChannelID.String(), "server": server, "tool": remote,
			"task": t.ID.String(), "connection": res.ConnectionID.String(), "side": res.Side,
		},
	})
	err = f.chat.WriteAnswer(ctx, t.ReplyID, text, answer)
	if err != nil && !answerGone(err) {
		return err
	}
	if err != nil { // removed meanwhile: the answer still says it ended
		_ = f.chat.WriteAnswer(ctx, t.ReplyID, "", assistant.FailedAnswer(chat.ProblemNoAccess))
	}
	return f.store.EndLongJob(ctx, t.ID)
}

// end closes the job's answer as failed with problem, cancels the MCP
// task when cancel says the server still runs it (best effort: it ends on
// its own at its time to live), and ends the job.
func (f *LongJobs) end(ctx context.Context, t AssistantTask, cancel bool, problem chat.AnswerProblem) error {
	if cancel {
		_ = f.conns.CancelTask(ctx, longJobScope(t), t.ServerID, t.RemoteID)
	}
	err := f.chat.WriteAnswer(ctx, t.ReplyID, "", assistant.FailedAnswer(problem))
	if err != nil && !answerGone(err) {
		return err
	}
	return f.store.EndLongJob(ctx, t.ID)
}

// answerGone says an answer can take nothing more: closed, deleted, or the
// assistant may no longer write there.
func answerGone(err error) bool {
	return errors.Is(err, chat.ErrAnswerClosed) || errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrForbidden) ||
		errors.Is(err, chat.ErrArchived) || errors.Is(err, chat.ErrEncrypted)
}

// longJobScope is the run's scope a job was started in: the person's in
// their direct conversation with the assistant, else the channel's, beside
// a guest as it was then.
func longJobScope(t AssistantTask) runs.RunScope {
	s := runs.RunScope{AssistantID: t.AssistantID, Guests: t.Guests}
	if t.Asked == chat.AskedByDirect {
		s.PersonID = t.UserID
	} else {
		s.ChannelID = t.ChannelID
	}
	return s
}

// progress shows a job's new status message in its answer, as the run's
// rules let it be shown (assistant.StatusShown); ended says the answer could take
// it no more, so the job ended.
func (f *LongJobs) progress(ctx context.Context, t AssistantTask, msg string) (ended bool, err error) {
	if msg == "" {
		return false, nil
	}
	chain, err := f.hooks.Chain(ctx, longJobScope(t))
	if err != nil {
		return false, err
	}
	shown := runs.StatusShown(chain, t.Tool, msg)
	if shown == "" || shown == t.Status {
		return false, nil
	}
	if err := f.chat.WriteAnswer(ctx, t.ReplyID, shown, chat.Answer{State: chat.AnswerWriting}); err != nil {
		if answerGone(err) {
			return true, f.end(ctx, t, true, chat.ProblemNoAccess)
		}
		return false, err
	}
	return false, f.store.LongJobProgress(ctx, t.ID, shown)
}
