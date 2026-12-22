// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// targeted stores a hook that denies tool on targets.
func (a *rig) targeted(tool string, targets ...string) {
	a.t.Helper()
	h := hooks.Hook{
		ID: uuid.NewV7(), Scope: hooks.ScopeChannel, OwnerID: a.general, Name: "not there", Action: hooks.ActionDeny,
		Tools: []string{tool}, Targets: targets, Mode: hooks.ModeActive, CreatedAt: a.now,
	}
	if err := a.rules.InsertHook(a.t.Context(), h, assistant.Event{}); err != nil {
		a.t.Fatal(err)
	}
}

// An id the model spells differently names the same message and meets the
// same rule; one that does not parse never reaches a hook or a tool.
func TestARuleHoldsHoweverTheModelSpellsTheId(t *testing.T) {
	a := newAnswers(t)
	j := a.askIn(a.general, "please react")
	a.targeted("react", "messages/"+j.MessageID.String())
	id := j.MessageID.String()
	spellings := []string{
		strings.ToUpper(id), "{" + id + "}", "urn:uuid:" + id, strings.ReplaceAll(id, "-", ""), "not-an-id",
	}
	var calls []runs.ToolCall
	for i, s := range spellings {
		calls = append(calls, runs.ToolCall{ID: string(rune('a' + i)), Name: "react", Input: map[string]any{"message": s, "emoji": "👍"}})
	}
	a.writer.Rounds = []assistanttest.Round{{Calls: calls}}
	a.answer(j)
	if a.reacted(j.MessageID) {
		t.Fatal("a spelling passed the rule")
	}
	results := a.writer.Calls()[1].Turns[0].Results
	for i, r := range results[:4] {
		if !strings.Contains(r.Content, "does not allow") {
			t.Errorf("%s: %+v", spellings[i], r)
		}
	}
	if !strings.Contains(results[4].Content, "not valid") {
		t.Errorf("unparsed: %+v", results[4])
	}
	if got := a.writer.Calls()[1].Turns[0].Calls[0].Input["message"]; got != id {
		t.Errorf("the call's id stays %v", got)
	}
}

// A rule on a thread's first message holds for reading it through a reply.
func TestARuleOnAThreadsFirstMessageCoversItsReplies(t *testing.T) {
	a := newAnswers(t)
	root, err := a.chats.Post(a.ada, a.general, chat.NewMessage{Markdown: "Private plans."})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := a.chats.Post(a.ada, a.general, chat.NewMessage{Markdown: "More plans.", ThreadRootID: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	a.targeted("read_thread", "messages/"+root.ID.String())
	j := a.askIn(a.general, "what is in the thread?")
	a.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{{ID: "1", Name: "read_thread", Input: map[string]any{"message": reply.ID.String()}}}}}
	a.answer(j)
	if r := a.writer.Calls()[1].Turns[0].Results[0]; !strings.Contains(r.Content, "does not allow") || strings.Contains(r.Content, "plans") {
		t.Errorf("result %+v", r)
	}
}

// deciding is the chat service on which the person decides the moment the
// answer would begin to wait, as if the decision came in between the run's
// Ask and its finish; fail makes that write fail once.
type deciding struct {
	chatParts
	decide func()
	fail   error
}

func (d *deciding) WriteAnswer(ctx context.Context, replyID uuid.UUID, text string, a chat.Answer) error {
	if a.State == chat.AnswerWaiting && d.decide != nil {
		d.decide()
		d.decide = nil
		if err := d.fail; err != nil {
			d.fail = nil
			return err
		}
	}
	return d.answersPart.WriteAnswer(ctx, replyID, text, a)
}

// confirmOnWait has ada confirm the answer's pending call as it begins to
// wait.
func (a *rig) confirmOnWait(j chat.AnswerJob, fail error) *deciding {
	return &deciding{chatParts: a.chats, fail: fail, decide: func() {
		c, err := a.rules.Latest(a.t.Context(), j.ReplyID)
		if err != nil {
			a.t.Fatal(err)
		}
		if _, err := a.decider().Decide(a.ada, c.ID, c.Call.Hash(), true, false, nil); err != nil {
			a.t.Fatal(err)
		}
	}}
}

// A decision that comes before the answer waits is resumed once, by its
// own job, after the answer began to wait; that job running again does
// nothing.
func TestADecisionBeforeTheAnswerWaitsIsResumedOnce(t *testing.T) {
	a := newAnswers(t)
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	if err := a.answererOn(a.confirmOnWait(j, nil)).Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	resume := a.rules.Resumed()[0]
	a.answer(resume)
	a.answer(resume)
	a.answer(j)
	if !a.reacted(j.MessageID) || len(a.writer.Calls()) != 2 {
		t.Errorf("reacted %v after %d model calls", a.reacted(j.MessageID), len(a.writer.Calls()))
	}
	if got := a.reply(j); got.Answer.State != chat.AnswerDone {
		t.Errorf("answer %+v", got.Answer)
	}
}

// When the answer could not be made to wait after the person decided, the
// decision's job waits while the answer still writes, and the answer's own
// job, run again, resumes the decided call: once, not anew.
func TestAFailedWaitAfterADecisionResumesOnce(t *testing.T) {
	a := newAnswers(t)
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	if err := a.answererOn(a.confirmOnWait(j, errors.New("database gone"))).Answer(t.Context(), j); err == nil {
		t.Fatal("the failed write went unnoticed")
	}
	resume := a.rules.Resumed()[0]
	if err := a.answerer().Answer(t.Context(), resume); !errors.Is(err, runs.ErrNotYet) {
		t.Fatalf("the decision's job while the answer writes: %v", err)
	}
	a.answer(j)
	a.answer(resume)
	if !a.reacted(j.MessageID) || len(a.writer.Calls()) != 2 {
		t.Errorf("reacted %v after %d model calls", a.reacted(j.MessageID), len(a.writer.Calls()))
	}
	if turn := a.writer.Calls()[1].Turns[0]; runs.ProviderCallID(turn.Calls[0].ID) != "call-1" || turn.Results[0].IsError {
		t.Errorf("resumed %+v", turn)
	}
}

// The resumed call knows the rounds before it: what was read, and the
// calls of its own round that already ran.
func TestAResumedAnswerKnowsWhatAlreadyRan(t *testing.T) {
	a := newAnswers(t)
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "read, then react")
	read := runs.ToolCall{ID: "read-1", Name: "read_thread", Input: map[string]any{"message": j.MessageID.String()}}
	react := runs.ToolCall{ID: "react-1", Name: "react", Input: map[string]any{"message": j.MessageID.String(), "emoji": "👍"}}
	a.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{read}}, {Pieces: []string{"Read it."}, Calls: []runs.ToolCall{read, react}}}
	a.answer(j)
	c, err := a.rules.Latest(t.Context(), j.ReplyID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.decider().Decide(a.ada, c.ID, c.Call.Hash(), true, false, nil); err != nil {
		t.Fatal(err)
	}
	a.answer(a.rules.Resumed()[0])
	turns := a.writer.Calls()[2].Turns
	if len(turns) != 2 || runs.ProviderCallID(turns[0].Calls[0].ID) != "read-1" || len(turns[0].Results) != 1 ||
		len(turns[1].Calls) != 2 || len(turns[1].Results) != 2 || runs.ProviderCallID(turns[1].Results[1].CallID) != "react-1" || turns[1].Results[1].IsError {
		t.Errorf("turns %+v", turns)
	}
	if !a.reacted(j.MessageID) {
		t.Error("no reaction")
	}
}

// A model that calls a tool after it was told it may not ends the answer
// with what it wrote: no further round.
func TestAModelPastItsToolCallsStops(t *testing.T) {
	a := newAnswers(t)
	a.limits.MaxToolCalls = 1
	j := a.askIn(a.general, "read")
	read := runs.ToolCall{ID: "1", Name: "read_thread", Input: map[string]any{"message": j.MessageID.String()}}
	a.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{read}}, {Pieces: []string{"So far."}, Calls: []runs.ToolCall{read}}}
	a.answer(j)
	calls := a.writer.Calls()
	if len(calls) != 2 || !calls[1].NoMoreTools {
		t.Fatalf("%d model calls", len(calls))
	}
	if got := a.reply(j); got.Answer.State != chat.AnswerDone || got.Markdown != "So far." {
		t.Errorf("answer %+v %q", got.Answer, got.Markdown)
	}
}

// A model that calls a tool after it was told it may not, and wrote
// nothing, has the call refused and one more round to write; calling
// again then ends the answer with what it wrote. Both calls past
// the limit are audited as limited.
func TestAModelPastItsToolCallsGetsOneRoundToWrite(t *testing.T) {
	a := newAnswers(t)
	a.limits.MaxToolCalls = 1
	j := a.askIn(a.general, "read")
	read := runs.ToolCall{ID: "1", Name: "read_thread", Input: map[string]any{"message": j.MessageID.String()}}
	again := runs.ToolCall{ID: "2", Name: "read_thread", Input: read.Input}
	a.writer.Rounds = []assistanttest.Round{
		{Calls: []runs.ToolCall{read}}, {Calls: []runs.ToolCall{again}}, {Pieces: []string{"Here."}, Calls: []runs.ToolCall{again}},
	}
	a.answer(j)
	calls := a.writer.Calls()
	if len(calls) != 3 || !calls[2].NoMoreTools || len(calls[2].Tools) != len(calls[0].Tools) {
		t.Fatalf("%d model calls", len(calls))
	}
	if r := calls[2].Turns[1].Results; len(r) != 1 || !r[0].IsError {
		t.Errorf("the call past the limit ran: %+v", r)
	}
	if got := a.reply(j); got.Answer.State != chat.AnswerDone || got.Markdown != "Here." {
		t.Errorf("answer %+v %q", got.Answer, got.Markdown)
	}
	limited := 0
	for _, e := range a.audit.Entries() {
		if e.Action == audit.AssistantToolCalled && e.Details["outcome"] == "limited" {
			limited++
		}
	}
	if limited != 2 {
		t.Errorf("%d calls audited as limited, want 2", limited)
	}
}

// failingOnce is the confirmations with Prune failing, once.
type failingOnce struct {
	*assistanttest.Hooks
	prune error
}

func (f *failingOnce) Prune(ctx context.Context, before, decidedBefore time.Time) error {
	if err := f.prune; err != nil {
		f.prune = nil
		return err
	}
	return f.Hooks.Prune(ctx, before, decidedBefore)
}

// A failing prune does not keep the sweep from closing answers; one whose
// close failed stays pending, so the next sweep closes it: no answer is
// left waiting for a call that no longer waits.
func TestExpiryClosesTheAnswerFirst(t *testing.T) {
	a := newAnswers(t)
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	a.answer(j)
	a.now = a.now.Add(a.limits.ConfirmFor)
	closing := &conversations{chatParts: a.chats, closing: errors.New("database gone")}
	confirmations := &failingOnce{Hooks: a.rules, prune: errors.New("prune failed")}
	if n, err := a.answererWith(closing, confirmations, a.writer).ExpireWaiting(t.Context()); n != 0 || err == nil {
		t.Fatalf("expired %d: %v", n, err)
	}
	if c, _ := a.rules.Latest(t.Context(), j.ReplyID); c.State != runs.ConfirmationPending {
		t.Fatalf("expired before its answer closed: %+v", c)
	}
	if n, err := a.answererWith(a.chats, confirmations, a.writer).ExpireWaiting(t.Context()); n != 1 || err != nil {
		t.Fatalf("expired %d: %v", n, err)
	}
	if got := a.reply(j); got.Answer.State != chat.AnswerFailed || got.Answer.Problem != chat.ProblemNotConfirmed {
		t.Errorf("answer %+v", got.Answer)
	}
}

// An observer's answer, which nobody asked for, is offered no writing
// tool, and a call of one asks nobody.
func TestAnObserversAnswerAsksNobody(t *testing.T) {
	o := newObserved(t, `{"act":"reply"}`)
	o.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := o.say("Can someone react to this?")
	o.observe(j)
	answer := o.chatStore.Jobs()[0]
	o.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{
		{ID: "1", Name: "react", Input: map[string]any{"message": j.MessageID.String(), "emoji": "👍"}},
	}}}
	if err := o.answererWith(o.chats, o.rules, o.decider).Answer(t.Context(), answer); err != nil {
		t.Fatal(err)
	}
	if offers(o.decider.answered[0], "react") {
		t.Error("react offered to an observer's answer")
	}
	if _, err := o.rules.Latest(t.Context(), answer.ReplyID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a confirmation was asked: %v", err)
	}
	if r := o.decider.answered[1].Turns[0].Results[0]; !strings.Contains(r.Content, "cannot be asked") || o.reacted(j.MessageID) {
		t.Errorf("result %+v", r)
	}
}

// called counts the calls of tool that ran.
func (a *rig) called(tool string) int {
	n := 0
	for _, e := range a.audit.Entries() {
		if e.Action == audit.AssistantToolCalled && e.Details["tool"] == tool && e.Details["outcome"] == "called" {
			n++
		}
	}
	return n
}

// A decision's job that failed after its call ran, run again, closes the
// answer as failed: the call runs once.
func TestAResumeRunAgainAfterItsCallRanDoesNotRunItTwice(t *testing.T) {
	a := newAnswers(t)
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	a.answer(j)
	c, err := a.rules.Latest(t.Context(), j.ReplyID)
	if err != nil || len(c.Turns) == 0 {
		t.Fatalf("%+v: %v", c, err)
	}
	if _, err := a.decider().Decide(a.ada, c.ID, c.Call.Hash(), true, false, nil); err != nil {
		t.Fatal(err)
	}
	resume := a.rules.Resumed()[0]
	closing := &conversations{chatParts: a.chats, closing: errors.New("database gone")}
	if err := a.answererOn(closing).Answer(t.Context(), resume); err == nil {
		t.Fatal("the failed close went unnoticed")
	}
	if c, _ := a.rules.Latest(t.Context(), j.ReplyID); c.ResumedBy != runs.ResumedByDecision || len(c.Turns) != 0 {
		t.Errorf("taken %+v: once taken it keeps no rounds", c)
	}
	a.answer(resume)
	if n := a.called("react"); n != 1 || len(a.writer.Calls()) != 2 {
		t.Errorf("react ran %d times after %d model calls", n, len(a.writer.Calls()))
	}
	if got := a.reply(j); got.Answer.State != chat.AnswerFailed {
		t.Errorf("answer %+v", got.Answer)
	}
}

// The answer's own job, run again twice after the decision came before
// the answer could wait, resumes once and then closes the answer.
func TestTheAskingJobRunAgainTwiceResumesOnce(t *testing.T) {
	a := newAnswers(t)
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	if err := a.answererOn(a.confirmOnWait(j, errors.New("database gone"))).Answer(t.Context(), j); err == nil {
		t.Fatal("the failed wait went unnoticed")
	}
	closing := &conversations{chatParts: a.chats, closing: errors.New("database gone")}
	if err := a.answererOn(closing).Answer(t.Context(), j); err == nil {
		t.Fatal("the failed close went unnoticed")
	}
	a.answer(j)
	a.answer(a.rules.Resumed()[0])
	if n := a.called("react"); n != 1 || len(a.writer.Calls()) != 2 {
		t.Errorf("react ran %d times after %d model calls", n, len(a.writer.Calls()))
	}
	if got := a.reply(j); got.Answer.State != chat.AnswerFailed {
		t.Errorf("answer %+v", got.Answer)
	}
}

// An expired confirmation keeps no rounds.
func TestAnExpiredConfirmationKeepsNoRounds(t *testing.T) {
	a := newAnswers(t)
	a.rule(hooks.ScopeOrganization, uuid.UUID{}, hooks.ActionConfirm, "react")
	j := a.askIn(a.general, "please react")
	a.reactTo(j)
	a.answer(j)
	a.now = a.now.Add(a.limits.ConfirmFor)
	if n, err := a.answerer().ExpireWaiting(t.Context()); n != 1 || err != nil {
		t.Fatalf("expired %d: %v", n, err)
	}
	if c, _ := a.rules.Latest(t.Context(), j.ReplyID); c.State != runs.ConfirmationExpired || len(c.Turns) != 0 {
		t.Errorf("expired %+v", c)
	}
}
