// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

type answerer struct {
	err       error
	got       []chat.AnswerJob
	abandoned int
}

func (a *answerer) Answer(_ context.Context, j chat.AnswerJob) error {
	a.got = append(a.got, j)
	return a.err
}

func (a *answerer) Abandon(context.Context, chat.AnswerJob) error { a.abandoned++; return nil }
func (a *answerer) Timeout() time.Duration                        { return time.Minute }

func job(attempt int) *river.Job[answerArgs] {
	return &river.Job[answerArgs]{
		JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: queue.MaxAttempts},
		Args:   answerArgs{ReplyID: uuid.NewV7(), MessageID: uuid.NewV7(), AssistantID: uuid.NewV7(), RequestedBy: uuid.NewV7()},
	}
}

func TestTheWorkerHandsTheJobToTheAnswerer(t *testing.T) {
	a := &answerer{}
	j := job(1)
	if err := NewWorker(a, time.Second).Work(t.Context(), j); err != nil || len(a.got) != 1 || a.got[0] != j.Args.job() {
		t.Errorf("%v, %+v", err, a.got)
	}
}

// A busy person's job, and a decision's job whose answer does not wait
// yet, wait without using an attempt; the decision's job names its
// confirmation.
func TestABusyPersonsJobWaitsWithoutUsingAnAttempt(t *testing.T) {
	for _, cause := range []error{runs.ErrBusy, runs.ErrNotYet} {
		a := &answerer{err: cause}
		j := job(queue.MaxAttempts)
		j.Args.Confirmation = uuid.NewV7()
		err := NewWorker(a, time.Second).Work(t.Context(), j)
		if _, ok := errors.AsType[*river.JobSnoozeError](err); !ok || a.abandoned != 0 || a.got[0].Confirmation != j.Args.Confirmation {
			t.Errorf("%v: %v, abandoned %d", cause, err, a.abandoned)
		}
	}
}

func TestAFailedLastAttemptClosesTheAnswer(t *testing.T) {
	a := &answerer{err: errors.New("database down")}
	w := NewWorker(a, time.Second)
	if err := w.Work(t.Context(), job(1)); err == nil || a.abandoned != 0 {
		t.Errorf("first attempt: %v, abandoned %d", err, a.abandoned)
	}
	if err := w.Work(t.Context(), job(queue.MaxAttempts)); err == nil || a.abandoned != 1 {
		t.Errorf("last attempt: %v, abandoned %d", err, a.abandoned)
	}
}

func TestAnAnswerIsEnqueuedOnceOnItsQueue(t *testing.T) {
	opts := answerArgs{}.InsertOpts()
	if opts.Queue != queue.Name || !opts.UniqueOpts.ByArgs || opts.MaxAttempts != queue.MaxAttempts {
		t.Errorf("%+v", opts)
	}
	if err := (&AnswerQueue{}).EnqueueTx(t.Context(), nil, chat.AnswerJob{}); err == nil {
		t.Error("a queue without client enqueued")
	}
}

// wakeGrants is the api's grants as the store keeps them: the grant a
// task's wake may have, by the task.
type wakeGrants map[uuid.UUID]runs.ToolGrant

func (wakeGrants) PutToolGrantTx(context.Context, uuid.UUID, runs.ToolGrant, time.Time) error {
	return nil
}
func (wakeGrants) ExtendToolGrantTx(context.Context, uuid.UUID, time.Time) error { return nil }
func (w wakeGrants) WakeGrantTx(_ context.Context, itemID uuid.UUID) (runs.ToolGrant, bool, error) {
	g, ok := w[itemID]
	return g, ok, nil
}

// A person's mention grants its run the tools of answers with their key;
// an observer's answer grants nothing. A follow-up or a task grants its
// run what the store vouches for, as the person who set it, with the key
// of the run that set it; a wake the store does not vouch for, or of
// someone else, or of another kind, grants nothing.
func TestAPersonsAnswerGrantsTheToolsOfAnswers(t *testing.T) {
	key, person, assistantID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	followUp, stranger, ownTask := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	q := &AnswerQueue{Grants: wakeGrants{
		followUp: {RequestedBy: person, AssistantID: assistantID, KeyID: key, Woken: true, Place: runs.PlaceMentions},
		ownTask:  {RequestedBy: person, AssistantID: assistantID, Woken: true},
		stranger: {RequestedBy: uuid.NewV7(), AssistantID: assistantID, Woken: true},
	}}
	grantOf := func(j chat.AnswerJob) (runs.ToolGrant, bool) {
		g, ok, err := q.grantOf(t.Context(), nil, j)
		if err != nil {
			t.Fatal(err)
		}
		return g, ok
	}
	woken := func(kind wakes.WakeKind, item uuid.UUID) chat.AnswerJob {
		return chat.AnswerJob{RequestedBy: person, AssistantID: assistantID, Asked: chat.AskedByMention, Wake: &wakes.Wake{Kind: kind, ItemID: item}}
	}
	if g, ok := grantOf(woken(wakes.WakeFollowUp, followUp)); !ok || !g.Woken || g.KeyID != key || g.Place != "mentions" {
		t.Errorf("a follow-up: %+v %v", g, ok)
	}
	// The task's asking, which the work role wrote, does not make a
	// mention's follow-up private.
	forged := woken(wakes.WakeFollowUp, followUp)
	forged.Asked = chat.AskedByDirect
	if g, ok := grantOf(forged); !ok || g.Place != "mentions" {
		t.Errorf("a follow-up asked as direct: %+v %v", g, ok)
	}
	if g, ok := grantOf(woken(wakes.WakeTask, ownTask)); !ok || g.Place != "answers" {
		t.Errorf("the person's own task: %+v %v", g, ok)
	}
	for _, j := range []chat.AnswerJob{woken(wakes.WakeTask, uuid.NewV7()), woken(wakes.WakeFollowUp, stranger), woken(wakes.WakeMeeting, followUp)} {
		if g, ok := grantOf(j); ok {
			t.Errorf("%+v is granted %+v", j.Wake, g)
		}
	}
	g, ok := grantOf(chat.AnswerJob{RequestedBy: person, KeyID: key, Asked: chat.AskedByMention})
	if !ok || g.RequestedBy != person || g.KeyID != key || g.Place != runs.PlaceMentions {
		t.Errorf("%+v %v", g, ok)
	}
	if g, ok := grantOf(chat.AnswerJob{RequestedBy: person, Asked: chat.AskedByDirect}); !ok || g.Place != "answers" {
		t.Errorf("a direct message: %+v %v", g, ok)
	}
	for _, asked := range []chat.Asking{"", chat.AskedByObserver, chat.AskedByEventRule} {
		if _, ok := grantOf(chat.AnswerJob{RequestedBy: person, Asked: asked}); ok {
			t.Errorf("an answer asked by %q is granted tools", asked)
		}
	}
}

// The grant of an answer to a message a workflow's run posted names the
// workflow and the run's depth; to a person's own message, none.
func TestARunsMentionGrantsAsThatRunsEffect(t *testing.T) {
	q := &AnswerQueue{Grants: wakeGrants{}}
	for name, run := range map[string]chat.WorkflowRun{
		"a person's": {},
		"a run's":    {WorkflowID: uuid.NewV7(), ID: uuid.NewV7(), Depth: 2},
	} {
		g, ok, err := q.grantOf(t.Context(), nil, chat.AnswerJob{RequestedBy: uuid.NewV7(), Asked: chat.AskedByMention, Run: run})
		if err != nil || !ok || g.WorkflowID != run.WorkflowID || g.RunDepth != run.Depth {
			t.Errorf("%s mention: %+v %v %v", name, g, ok, err)
		}
	}
}

// A workflow's step gets its owner's grant without a key, unattended, in
// a place others read; only with the workflow's wake, asked as a
// workflow.
func TestAWorkflowsStepGetsItsOwnersGrant(t *testing.T) {
	key, person, assistantID, ownTask := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	q := &AnswerQueue{Grants: wakeGrants{ownTask: {RequestedBy: person, AssistantID: assistantID, Woken: true}}}
	grantOf := func(j chat.AnswerJob) (runs.ToolGrant, bool) {
		g, ok, err := q.grantOf(t.Context(), nil, j)
		if err != nil {
			t.Fatal(err)
		}
		return g, ok
	}
	step := chat.AnswerJob{RequestedBy: person, AssistantID: assistantID, KeyID: key, Asked: chat.AskedByWorkflow,
		Wake: &wakes.Wake{Kind: wakes.WakeWorkflow, WorkflowID: ownTask, RunDepth: 2}}
	if g, ok := grantOf(step); !ok || g.WorkflowID != ownTask || g.RunDepth != 2 ||
		g.RequestedBy != person || g.KeyID != (uuid.UUID{}) || !g.Woken || !g.PersonSet || g.Place != runs.PlaceMentions {
		t.Errorf("a workflow's step: %+v %v", g, ok)
	}
	for _, j := range []chat.AnswerJob{
		{RequestedBy: person, Asked: chat.AskedByWorkflow},
		{RequestedBy: person, Asked: chat.AskedByWorkflow, Wake: &wakes.Wake{Kind: wakes.WakeTask, ItemID: ownTask}},
		{RequestedBy: person, Asked: chat.AskedByMention, Wake: &wakes.Wake{Kind: wakes.WakeWorkflow}},
	} {
		if g, ok := grantOf(j); ok {
			t.Errorf("%s with %+v is granted %+v", j.Asked, j.Wake, g)
		}
	}
}

type observer struct {
	err error
	got []chat.ObserveJob
}

func (o *observer) Observe(_ context.Context, j chat.ObserveJob) error {
	o.got = append(o.got, j)
	return o.err
}

func (o *observer) Timeout() time.Duration { return time.Minute }

func TestTheObserveWorkerHandsTheJobOnAndWaitsWhenBusy(t *testing.T) {
	o := &observer{}
	j := &river.Job[observeArgs]{
		JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: queue.MaxAttempts},
		Args:   observeArgs{DecisionID: uuid.NewV7(), MessageID: uuid.NewV7(), ChannelID: uuid.NewV7(), AssistantID: uuid.NewV7()},
	}
	w := NewObserveWorker(o, time.Second)
	if err := w.Work(t.Context(), j); err != nil || len(o.got) != 1 || o.got[0] != j.Args.job() {
		t.Errorf("%v, %+v", err, o.got)
	}
	o.err = runs.ErrBusy
	if _, ok := errors.AsType[*river.JobSnoozeError](w.Work(t.Context(), j)); !ok {
		t.Error("a busy channel's job did not wait")
	}
	if opts := (observeArgs{}).InsertOpts(); opts.Queue != queue.Name || !opts.UniqueOpts.ByArgs {
		t.Errorf("%+v", opts)
	}
	if err := (&AnswerQueue{}).EnqueueObserveTx(t.Context(), nil, chat.ObserveJob{}); err == nil {
		t.Error("a queue without client enqueued")
	}
}

// A run a stop cut off is no failed attempt: its job goes back at once,
// for the next client, and is not abandoned on its last attempt.
func TestAnInterruptedJobGoesBackWithoutUsingAnAttempt(t *testing.T) {
	a := &answerer{err: errors.Join(runs.ErrInterrupted, nil)}
	err := NewWorker(a, time.Second).Work(t.Context(), job(queue.MaxAttempts))
	snooze, ok := errors.AsType[*river.JobSnoozeError](err)
	if !ok || snooze.Duration != 0 || a.abandoned != 0 {
		t.Errorf("%v, abandoned %d", err, a.abandoned)
	}
	err = NewObserveWorker(&observer{err: runs.ErrInterrupted}, time.Second).Work(t.Context(), &river.Job[observeArgs]{})
	if snooze, ok := errors.AsType[*river.JobSnoozeError](err); !ok || snooze.Duration != 0 {
		t.Errorf("an observer's: %v", err)
	}
	// The stop may come before the run began.
	ctx, stop := context.WithCancel(t.Context())
	stop()
	err = NewWorker(&answerer{err: context.Canceled}, time.Second).Work(ctx, job(queue.MaxAttempts))
	if snooze, ok := errors.AsType[*river.JobSnoozeError](err); !ok || snooze.Duration != 0 {
		t.Errorf("stopped before its run: %v", err)
	}
}
