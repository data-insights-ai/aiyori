// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// fakeTools answers the connectors and the trust policy: a call asks each
// of next's questions in turn, then succeeds with answer.
type fakeTools struct {
	next     []connectors.CallQuestion
	answer   string
	standing bool
	asks     map[uuid.UUID][]connectors.CallQuestion
	calls    map[uuid.UUID]*connectors.Call
	order    []uuid.UUID
	allowed  []string
	ended    map[uuid.UUID]bool
	now      func() time.Time
	// titling runs once as the next question is written, before it is noted.
	titling func()
}

func newTools(now func() time.Time) *fakeTools {
	return &fakeTools{now: now, asks: map[uuid.UUID][]connectors.CallQuestion{}, calls: map[uuid.UUID]*connectors.Call{}, ended: map[uuid.UUID]bool{}}
}

func (f *fakeTools) step(c *connectors.Call) {
	c.ChangedAt = f.now()
	if left := f.asks[c.ID]; len(left) > 0 {
		c.State, c.CallQuestion, f.asks[c.ID] = connectors.CallAsks, left[0], left[1:]
		return
	}
	c.State, c.Answer = connectors.CallSucceeded, f.answer
}

func (f *fakeTools) StartCall(_ context.Context, in connectors.NewCall) error {
	c := &connectors.Call{NewCall: in}
	f.calls[in.ID], f.asks[in.ID] = c, slices.Clone(f.next)
	f.order = append(f.order, in.ID)
	f.step(c)
	return nil
}

func (f *fakeTools) CallOf(_ context.Context, id uuid.UUID) (connectors.Call, error) {
	if c, ok := f.calls[id]; ok {
		return *c, nil
	}
	return connectors.Call{}, connectors.ErrNotFound
}

func (f *fakeTools) AllowCall(_ context.Context, id uuid.UUID, digest string, _ bool) error {
	if c := f.calls[id]; c.State == connectors.CallAsks && c.Digest == digest {
		f.allowed = append(f.allowed, digest)
		f.step(c)
	}
	return nil
}

func (f *fakeTools) EndCall(_ context.Context, id uuid.UUID) error {
	f.ended[id] = true
	return nil
}

func (f *fakeTools) EndCalls(_ context.Context, workflowID uuid.UUID) error {
	for id, c := range f.calls {
		if c.WorkflowID == workflowID {
			f.ended[id] = true
		}
	}
	return nil
}

func (f *fakeTools) TitleOf(context.Context, uuid.UUID) (string, error) {
	if hook := f.titling; hook != nil {
		f.titling = nil
		hook()
	}
	return "Tickets", nil
}

func (f *fakeTools) CheckCall(_ context.Context, _ connectors.Run, _ uuid.UUID, tool string) (connectors.CallProblem, error) {
	if tool == "gone" {
		return connectors.CallNoTool, nil
	}
	return "", nil
}

func (f *fakeTools) StandingYes(_ context.Context, _ string, recipients []string) (bool, error) {
	return f.standing && len(recipients) == 0, nil
}

var ticketTool = uuid.NewV7()

// toolFlow calls a tool with what was typed and posts its answer.
var toolFlow = fmt.Sprintf(`{"trigger":{"kind":"command","command":"ticket"},"steps":[
  {"id":"c","kind":"connector","connectorId":%q,"tool":"create","input":{"title":"{{trigger.text}}","queue":"it"}},
  {"id":"p","kind":"post","text":"Made {{steps.c.answer.id}}","thread":"none"}]}`, ticketTool)

func (w *world) typed(wf workflows.Workflow, text string) {
	w.t.Helper()
	if _, err := w.runs.Start(w.as(w.member), wf.ID, text); err != nil {
		w.t.Fatal(err)
	}
	w.work()
}

// call is the one call made.
func (w *world) call() connectors.Call {
	w.t.Helper()
	if len(w.tools.order) != 1 {
		w.t.Fatalf("%d calls", len(w.tools.order))
	}
	return *w.tools.calls[w.tools.order[0]]
}

func (w *world) wantRun(wf workflows.Workflow, state workflows.RunState) {
	w.t.Helper()
	if r := w.onlyRun(wf); r.State != state {
		w.t.Errorf("the run is %s (%s); want %s", r.State, r.Error, state)
	}
}

// A tool that only reads answers at once. The call uses the channel's
// connectors, says which input holds data and whose words it may be.
func TestAConnectorStepCallsAToolAndReadsItsAnswer(t *testing.T) {
	w := newWorld(t)
	w.tools.answer = `{"id":"T-7"}`
	w.accounts.guests = map[uuid.UUID]bool{w.member: true}
	wf := w.create(toolFlow)
	w.typed(wf, "Printer")
	w.wantRun(wf, workflows.RunSucceeded)
	c := w.call()
	if c.ServerID != ticketTool || c.Tool != "create" || c.Input["title"] != "Printer" || c.Input["queue"] != "it" ||
		!slices.Equal(c.Filled, []string{"title"}) || c.ChannelID != w.channel || c.PersonID != (uuid.UUID{}) || !c.Guests ||
		!slices.Contains(c.People, w.member) {
		t.Errorf("called %+v", c.NewCall)
	}
	if posts := w.chat.posted(); len(posts) != 1 || posts[0].text != "Made T-7" {
		t.Errorf("posts %+v", posts)
	}
}

// Where the trust policy allows it, the version's confirmation in a
// browser session is the yes for a tool that writes; one an API key wrote
// waits until a session confirmed it.
func TestAStandingYesNeedsAConfirmedVersion(t *testing.T) {
	w := newWorld(t)
	w.tools.next, w.tools.standing = []connectors.CallQuestion{{Group: "connectors", Digest: "one"}}, true
	wf, err := w.defs.Create(key(w.owner), workflows.Request{
		Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Tickets", Definition: []byte(toolFlow),
	})
	if err != nil {
		t.Fatal(err)
	}
	w.typed(wf, "Printer")
	w.wantRun(wf, workflows.RunWaiting)
	if asked := w.confirmNotices(); len(asked) == 0 || asked[0] != w.owner || len(w.tools.allowed) != 0 {
		t.Fatalf("asked %v, allowed %v", asked, w.tools.allowed)
	}
	if _, err := w.defs.Confirm(w.as(w.owner), wf.ID, &wf.Version); err != nil {
		t.Fatal(err)
	}
	w.work()
	w.wantRun(wf, workflows.RunSucceeded)
	if posts := w.chat.posted(); !slices.Equal(w.tools.allowed, []string{"one"}) || len(posts) != 1 {
		t.Errorf("allowed %v, posts %+v", w.tools.allowed, posts)
	}
}

// A proposed workflow brings no yes: nothing starts it, and enabled with
// an API key its tool waits for the person, where a standing yes counts.
func TestAProposedWorkflowBringsNoYesToItsTools(t *testing.T) {
	w := newWorld(t)
	w.tools.next, w.tools.standing = []connectors.CallQuestion{{Group: "connectors", Digest: "one"}}, true
	draft, err := w.defs.Propose(w.as(w.owner), workflows.Request{
		Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Tickets", Definition: []byte(toolFlow),
	}, workflows.Proposed{By: w.other})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.runs.Start(w.as(w.owner), draft.ID, "Printer"); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a draft started: %v", err)
	}
	wf, err := w.defs.Update(key(w.owner), draft.ID, workflows.Change{Version: draft.Version, Enabled: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	w.typed(wf, "Printer")
	w.wantRun(wf, workflows.RunWaiting)
	if asked := w.confirmNotices(); len(asked) == 0 || asked[0] != w.owner || len(w.tools.allowed) != 0 {
		t.Errorf("asked %v, allowed %v", asked, w.tools.allowed)
	}
}

// callAsks is a world with a run whose guarded call asked the owner in the
// channel, even though the policy lets a standing yes count.
func callAsks(t *testing.T, more ...connectors.CallQuestion) (*world, workflows.Workflow, uuid.UUID) {
	t.Helper()
	w := newWorld(t)
	w.tools.standing = true
	w.tools.next = append([]connectors.CallQuestion{{Group: "mail", Guarded: true, Recipients: []string{"eve@elsewhere.example"}, Digest: "one"}}, more...)
	wf := w.create(toolFlow)
	w.typed(wf, "```\n<@channel> hi")
	w.wantRun(wf, workflows.RunWaiting)
	posts := w.chat.posted()
	if len(posts) != 1 || len(w.tools.allowed) != 0 {
		t.Fatalf("posts %+v, allowed %v", posts, w.tools.allowed)
	}
	return w, wf, posts[0].id
}

func (w *world) answers(message, person uuid.UUID, action string) {
	w.t.Helper()
	if !w.chat.answer(message, person, action, w.now) {
		w.t.Fatal("the answer was refused")
	}
	if err := w.runs.Answered(w.t.Context(), message); err != nil {
		w.t.Fatal(err)
	}
	w.work()
}

// A guarded call asks its workflow's owner alone, showing the tool, the
// input and whom it reaches; their yes lets that call out, once.
func TestAGuardedCallAsksItsOwner(t *testing.T) {
	w, wf, message := callAsks(t)
	text := w.chat.posted()[0].text
	for _, part := range []string{"`create`", "`Tickets`", `"queue": "it"`, "eve@elsewhere.example", "aufrufen"} {
		if !strings.Contains(text, part) {
			t.Errorf("the question misses %s: %s", part, text)
		}
	}
	if strings.Contains(text, "<@channel>") || strings.Contains(text, "\n<") {
		t.Errorf("the input breaks out of the question: %s", text)
	}
	if w.chat.answer(message, w.member, "a1", w.now) {
		t.Error("someone else answered")
	}
	w.answers(message, w.owner, "a1")
	w.wantRun(wf, workflows.RunSucceeded)
	if !slices.Equal(w.tools.allowed, []string{"one"}) || !w.chat.askOf(message).closed {
		t.Errorf("allowed %v, closed %v", w.tools.allowed, w.chat.askOf(message).closed)
	}
}

// A no fails the step, as no answer by the deadline does; neither lets
// the call out.
func TestARefusedCallFailsTheStep(t *testing.T) {
	w, wf, message := callAsks(t)
	w.answers(message, w.owner, "a2")
	w.wantRun(wf, workflows.RunFailed)

	late, lateFlow, unanswered := callAsks(t)
	late.now = late.now.Add(7*24*time.Hour + time.Minute)
	if err := late.runs.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	late.work()
	late.wantRun(lateFlow, workflows.RunFailed)
	if len(w.tools.allowed)+len(late.tools.allowed) != 0 || !late.chat.askOf(unanswered).closed {
		t.Errorf("allowed %v and %v", w.tools.allowed, late.tools.allowed)
	}
}

// The yes holds for what the message showed: a call that asks something
// else once allowed does not go out, and asks anew.
func TestAYesDoesNotCarryOverToAnotherQuestion(t *testing.T) {
	w, wf, message := callAsks(t, connectors.CallQuestion{Group: "mail", Guarded: true, Recipients: []string{"mallory@elsewhere.example"}, Digest: "two"})
	w.answers(message, w.owner, "a1")
	w.now = w.now.Add(2 * time.Minute)
	if err := w.runs.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.work()
	w.wantRun(wf, workflows.RunWaiting)
	posts := w.chat.posted()
	if !slices.Equal(w.tools.allowed, []string{"one"}) || w.call().State != connectors.CallAsks || len(posts) != 2 {
		t.Fatalf("allowed %v, the call %+v, posts %+v", w.tools.allowed, w.call(), posts)
	}
	w.answers(posts[1].id, w.owner, "a1")
	w.wantRun(wf, workflows.RunSucceeded)
}

// Canceling the run closes the question.
func TestACanceledRunClosesTheQuestion(t *testing.T) {
	w, wf, message := callAsks(t)
	if _, err := w.runs.Cancel(w.as(w.owner), w.onlyRun(wf).ID); err != nil {
		t.Fatal(err)
	}
	if !w.chat.askOf(message).closed {
		t.Error("the question is still open")
	}
}

// A tool the connector does not have is refused when the workflow is
// saved, and its name takes no data.
func TestAConnectorStepIsCheckedWhenSaved(t *testing.T) {
	w := newWorld(t)
	for tool, want := range map[string]string{"gone": "/definition/steps/0/tool", "{{trigger.text}}": "/definition/steps/0/tool", "create": ""} {
		def := fmt.Sprintf(`{"trigger":{"kind":"command","command":"x"},"steps":[{"id":"c","kind":"connector","connectorId":%q,"tool":%q}]}`, ticketTool, tool)
		v, err := w.defs.Validate(w.as(w.owner), workflows.Request{Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Tickets", Definition: []byte(def)})
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && len(v.Problems) != 0 || want != "" && (len(v.Problems) != 1 || v.Problems[0].Path != want) {
			t.Errorf("%s: %+v", tool, v.Problems)
		}
	}
}

// The text of an entry of the record is its author's, whom the run does
// not name: a run it is handed to is found for them.
func TestAnEntrysAuthorIsHandedOnWithItsText(t *testing.T) {
	w := newWorld(t)
	last := w.create(child)
	w.create(fmt.Sprintf(`{"trigger":{"kind":"recordChanged","change":"written"},"steps":[
	  {"id":"go","kind":"start","workflowId":%q,"text":"{{trigger.text}}"}]}`, last.ID))
	e := w.entry(memory.KindDecision)
	e.Text, e.OwnerID, e.ProposedBy = "my secret plan", uuid.UUID{}, w.other
	w.withEntries(e)
	if err := w.runs.EntryChanged(t.Context(), w.channel, e.ID, "written"); err != nil {
		t.Fatal(err)
	}
	w.work()
	started := w.runsOf(last)
	if len(started) != 1 || !strings.Contains(started[0].Data["trigger.text"], "secret") || !started[0].Involves(w.other) {
		t.Fatalf("the started run: %+v", started)
	}
	w.erasedOf(w.other, "secret", last)
}

// The yes to a workspace workflow's guarded call is an admin's: who
// enabled the version is asked, and answers, only while they are one.
func TestOnlyACurrentAdminAllowsAWorkspaceWorkflowsCall(t *testing.T) {
	for name, c := range map[string]struct {
		demotedBefore, demotedAfter bool
		asked, allowed              int
		state                       workflows.RunState
	}{
		"an admin":                    {asked: 1, allowed: 1, state: workflows.RunSucceeded},
		"demoted before the question": {demotedBefore: true, state: workflows.RunFailed},
		"demoted before their answer": {demotedAfter: true, asked: 1, state: workflows.RunFailed},
	} {
		w := newWorld(t)
		w.tools.next = []connectors.CallQuestion{{Group: "mail", Guarded: true, Digest: "one"}}
		w.accounts.admins = map[uuid.UUID]bool{w.admin: !c.demotedBefore}
		w.chat.members[w.channel][w.admin] = chat.RoleMember
		wf := w.workspace(toolFlow)
		if _, err := w.runs.StartIn(w.as(w.member), wf.ID, w.channel, "Printer"); err != nil {
			t.Fatal(err)
		}
		w.work()
		posts := w.chat.posted()
		if c.asked == 1 && len(posts) == 1 {
			w.accounts.admins[w.admin] = !c.demotedAfter
			w.answers(posts[0].id, w.admin, "a1")
		}
		list := w.inChannel(wf, w.channel)
		if c.asked == 0 && len(posts) != 0 || len(list) != 1 || list[0].State != c.state || len(w.tools.allowed) != c.allowed {
			t.Errorf("%s: posts %+v, runs %+v, allowed %v", name, posts, list, w.tools.allowed)
		}
	}
}
