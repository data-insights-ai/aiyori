// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// forkOf is a command's parallel step of the branches, joined as join
// says, and a post of what the join gives.
func forkOf(join string, branches ...string) string {
	out := ""
	for i, b := range branches {
		if i > 0 {
			out += ","
		}
		out += `{"steps":[` + b + `]}`
	}
	return `{"trigger":{"kind":"command","command":"fork"},"steps":[
	  {"id":"fork","kind":"parallel"` + join + `,"branches":[` + out + `]},
	  {"id":"say","kind":"post","text":"ended {{steps.fork.ended}} of {{steps.fork.endedCount}}"}]}`
}

func asking(id string) string {
	return `{"id":"` + id + `","kind":"ask","people":["{{trigger.person}}"],"question":"` + id + `?","actions":["Yes"]}`
}

// A parallel step that joins on any goes on once one branch ended: the
// join cancels the branch still open and closes its buttons.
func TestAJoinOnAnyCancelsTheOpenBranches(t *testing.T) {
	w := newWorld(t)
	wf := w.create(forkOf(`,"join":"any"`, asking("q"), `{"id":"p","kind":"post","text":"quick"}`))
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	d := w.run(started.ID)
	posts := w.chat.posted()
	if d.State != workflows.RunSucceeded || len(posts) != 3 {
		t.Fatalf("run %s %s, posts %+v; want it to go on after the post's branch", d.State, d.Error, posts)
	}
	if posts[2].text != "ended 2 of 1" {
		t.Errorf("after the join: %q", posts[2].text)
	}
	if !w.chat.askOf(posts[0].id).closed {
		t.Error("the canceled branch's buttons stay open")
	}
	states := map[string]workflows.StepState{}
	for _, st := range d.Steps {
		states[st.StepID] = st.State
	}
	if states["q"] != workflows.StepSkipped || states["p"] != workflows.StepSucceeded || states["fork"] != workflows.StepSucceeded {
		t.Errorf("steps %v", states)
	}
}

// A parallel step that joins on all waits for every branch: each wait
// overlaps, and an answer to either moves its branch alone.
func TestAJoinOnAllWaitsForEveryBranch(t *testing.T) {
	w := newWorld(t)
	wf := w.create(forkOf(``, asking("a"), asking("b")))
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || len(posts) != 2 {
		t.Fatalf("run %s %s, posts %+v; want both asks waiting", d.State, d.Error, posts)
	}
	for i, p := range posts {
		if !w.chat.answer(p.id, w.member, "a1", w.now) {
			t.Fatalf("answer %d", i)
		}
		if err := w.runs.Answered(context.Background(), p.id); err != nil {
			t.Fatal(err)
		}
		w.work()
		d := w.run(started.ID)
		want := workflows.RunWaiting
		if i == 1 {
			want = workflows.RunSucceeded
		}
		if d.State != want {
			t.Fatalf("after answer %d: run %s %s", i, d.State, d.Error)
		}
	}
	if posts := w.chat.posted(); len(posts) != 3 || posts[2].text != "ended 1,2 of 2" {
		t.Errorf("posts %+v", posts)
	}
}

func posting(id string) string { return `{"id":"` + id + `","kind":"post","text":"` + id + `"}` }

// startFork starts a workflow of a parallel step and works its jobs.
func (w *world) startFork(def string) uuid.UUID {
	w.t.Helper()
	started, err := w.runs.Start(w.as(w.member), w.create(def).ID, "")
	if err != nil {
		w.t.Fatal(err)
	}
	w.work()
	return started.ID
}

// A join on n goes on once n branches ended and cancels the rest.
func TestAJoinOnNGoesOnOnceThatManyEnded(t *testing.T) {
	w := newWorld(t)
	run := w.startFork(forkOf(`,"join":"n","n":2`, asking("q"), posting("a"), posting("b")))
	posts := w.chat.posted()
	if d := w.run(run); d.State != workflows.RunSucceeded || len(posts) != 4 || posts[3].text != "ended 2,3 of 2" {
		t.Fatalf("run %s %s, posts %+v", d.State, d.Error, posts)
	}
	if !w.chat.askOf(posts[0].id).closed {
		t.Error("the canceled branch's buttons stay open")
	}
}

// A parallel step in a branch joins first; the outer one then joins on
// its own branches.
func TestAParallelStepInABranchJoinsFirst(t *testing.T) {
	w := newWorld(t)
	inner := `{"id":"inner","kind":"parallel","branches":[{"steps":[` + posting("a") + `]},{"steps":[` + posting("b") + `]}]}`
	run := w.startFork(forkOf(``, inner+`,{"id":"c","kind":"post","text":"inner {{steps.inner.endedCount}}"}`, posting("d")))
	posts := w.chat.posted()
	texts := make([]string, len(posts))
	for i, p := range posts {
		texts[i] = p.text
	}
	if d := w.run(run); d.State != workflows.RunSucceeded || !slices.Contains(texts, "inner 2") || texts[len(texts)-1] != "ended 1,2 of 2" {
		t.Errorf("run %s %s, posts %q", d.State, d.Error, texts)
	}
}

// A step that fails in a branch fails the run, unless it says continue:
// then its branch goes on.
func TestAStepThatFailsInABranch(t *testing.T) {
	for _, c := range []struct {
		onFailure string
		want      workflows.RunState
	}{{"", workflows.RunFailed}, {`,"onFailure":"continue"`, workflows.RunSucceeded}} {
		w := newWorld(t)
		bad := `{"id":"bad","kind":"ask","people":[` + quoted(w.other) + `],"question":"?","actions":["Yes"]` + c.onFailure + `}`
		run := w.startFork(forkOf(``, bad+`,`+posting("after"), posting("b")))
		d := w.run(run)
		if d.State != c.want {
			t.Errorf("onFailure %q: run %s %s; want %s", c.onFailure, d.State, d.Error, c.want)
		}
		if c.want == workflows.RunFailed && d.Error != workflows.ErrorStepFailed {
			t.Errorf("the run failed with %s", d.Error)
		}
	}
}

// The join cancels an assistant's answer and closes a poll of a branch
// still open.
func TestAJoinCancelsAnAnswerAndClosesAPoll(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	ask := `{"id":"a","kind":"agent","agentId":"` + w.bot.String() + `","instruction":"Sum up."}`
	poll := `{"id":"p","kind":"poll","question":"Where?","options":["Pizza","Sushi"]}`
	run := w.startFork(forkOf(`,"join":"any"`, ask, poll, posting("quick")))
	if d := w.run(run); d.State != workflows.RunSucceeded {
		t.Fatalf("run %s %s", d.State, d.Error)
	}
	if len(w.chat.canceled) != 1 {
		t.Errorf("canceled answers %v; want the assistant's", w.chat.canceled)
	}
	closed := 0
	for _, p := range w.chat.posted() {
		if w.chat.pollOf(p.id).closed != nil {
			closed++
		}
	}
	if closed != 1 {
		t.Errorf("%d polls closed; want the branch's", closed)
	}
}

// A step that fails the run in one branch closes the buttons another
// branch still waits on, and leaves that step skipped.
func TestAFailingBranchClosesTheOtherBranchesForms(t *testing.T) {
	w := newWorld(t)
	bad := `{"id":"bad","kind":"ask","people":[` + quoted(w.other) + `],"question":"?","actions":["Yes"]}`
	run := w.startFork(forkOf(``, asking("q"), bad))
	d := w.run(run)
	posts := w.chat.posted()
	if d.State != workflows.RunFailed || len(posts) != 1 {
		t.Fatalf("run %s %s, posts %+v; want it failed after the ask", d.State, d.Error, posts)
	}
	if !w.chat.askOf(posts[0].id).closed {
		t.Error("the other branch's buttons stay open")
	}
	for _, st := range d.Steps {
		if st.StepID == "q" && st.State != workflows.StepSkipped {
			t.Errorf("the open ask is %s; want skipped", st.State)
		}
	}
}

// A person's cancel closes what the run left open, as a join does: an
// ask's buttons and a poll close, and the waiting step is skipped.
func TestACanceledRunClosesItsAskAndPoll(t *testing.T) {
	for _, kind := range []string{"ask", "poll"} {
		w := newWorld(t)
		def := pollThen
		if kind == "ask" {
			def = askThen(quoted(w.member), "")
		}
		run, msg := w.startAsk(def)
		if _, err := w.runs.Cancel(w.as(w.owner), run); err != nil {
			t.Fatal(err)
		}
		closed := w.chat.askOf(msg).closed
		if kind == "poll" {
			closed = w.chat.pollOf(msg).closed != nil
		}
		if !closed {
			t.Errorf("%s: still open after the cancel", kind)
		}
		for _, st := range w.run(run).Steps {
			if st.State != workflows.StepSkipped {
				t.Errorf("%s: step %s is %s; want skipped", kind, st.StepID, st.State)
			}
		}
	}
}

// A run another path ended while it waited on an ask or a poll (a new
// owner, here) has them closed by the round, and the step ends with it.
func TestTheRoundClosesTheAskAndPollOfAnEndedRun(t *testing.T) {
	for _, kind := range []string{"ask", "poll"} {
		w := newWorld(t)
		def := pollThen
		if kind == "ask" {
			def = askThen(quoted(w.member), "")
		}
		wf := w.create(def)
		started, err := w.runs.Start(w.as(w.member), wf.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		w.work()
		msg := w.chat.posted()[0].id
		w.chat.members[w.channel][w.member] = chat.RoleOwner
		if _, err := w.defs.Update(w.as(w.member), wf.ID, workflows.Change{Version: wf.Version, Definition: []byte(waitHour)}); err != nil {
			t.Fatal(err)
		}
		w.round()
		closed := w.chat.askOf(msg).closed
		if kind == "poll" {
			closed = w.chat.pollOf(msg).closed != nil
		}
		d := w.run(started.ID)
		if d.State != workflows.RunFailed || d.Error != workflows.ErrorOwnerChanged || !closed {
			t.Errorf("%s: run %s %s, closed %v; want it ended and closed", kind, d.State, d.Error, closed)
		}
		for _, st := range d.Steps {
			if st.State == workflows.StepRunning {
				t.Errorf("%s: step %s still runs", kind, st.StepID)
			}
		}
	}
}

// A cancel that looked before the job posted found nothing to close: the
// job, whose run ended meanwhile, closes what it posted, also when it
// stops at a later branch's claim, which the ended run refuses.
func TestACancelBeforeThePostClosesWhatTheJobPosted(t *testing.T) {
	for name, c := range map[string]struct {
		def    func(w *world) string
		closed func(w *world, msg uuid.UUID) bool
	}{
		"ask": {func(w *world) string { return askThen(quoted(w.member), "") }, askClosed},
		"poll": {func(*world) string { return pollThen }, func(w *world, msg uuid.UUID) bool {
			return w.chat.pollOf(msg).closed != nil
		}},
		"an ask in a branch, before the other branch's claim": {func(*world) string {
			return forkOf(``, asking("a"), asking("b"))
		}, askClosed},
		"agent": {func(w *world) string {
			w.chat.join(w.channel, w.bot)
			return `{"trigger":{"kind":"command"},"steps":[{"id":"a","kind":"agent","agentId":"` + w.bot.String() + `","instruction":"Sum up."}]}`
		}, func(w *world, msg uuid.UUID) bool { return slices.Contains(w.chat.canceled, msg) }},
	} {
		w := newWorld(t)
		started, err := w.runs.Start(w.as(w.member), w.create(c.def(w)).ID, "")
		if err != nil {
			t.Fatal(err)
		}
		w.chat.posting = func() {
			if _, err := w.runs.Cancel(w.as(w.owner), started.ID); err != nil {
				t.Error(err)
			}
		}
		w.work()
		opened := append(w.chat.posted(), wokenPosts(w)...)
		if d := w.run(started.ID); d.State != workflows.RunCanceled || len(opened) != 1 {
			t.Fatalf("%s: run %s, opened %+v; want it canceled after one post", name, d.State, opened)
		}
		if !c.closed(w, opened[0].id) {
			t.Errorf("%s: what the job opened stays open", name)
		}
	}
}

func askClosed(w *world, msg uuid.UUID) bool { return w.chat.askOf(msg).closed }

// wokenPosts are the answers the steps opened, as posts.
func wokenPosts(w *world) []post {
	var out []post
	for _, r := range w.chat.woken() {
		out = append(out, post{id: r.ReplyID})
	}
	return out
}
