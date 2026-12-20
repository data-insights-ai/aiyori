// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// fakeLabels answers runs.Labels and workflows.Labels from a table of the
// labels on each channel; an encrypted channel is never a place.
type fakeLabels struct {
	mu   sync.Mutex
	chat *fakeChat
	on   map[uuid.UUID][]uuid.UUID
}

func (l *fakeLabels) Label(_ context.Context, id uuid.UUID) (labels.Label, error) {
	return labels.Label{ID: id, Name: "customer"}, nil
}

func (l *fakeLabels) OfChannel(ctx context.Context, channelID uuid.UUID) ([]labels.Label, error) {
	if _, err := l.chat.Channel(ctx, channelID); err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []labels.Label
	for _, id := range l.on[channelID] {
		out = append(out, labels.Label{ID: id})
	}
	return out, nil
}

// place is chat's labels.Place: no encrypted or archived channel.
func (l *fakeLabels) place(channelID uuid.UUID) bool {
	l.chat.mu.Lock()
	defer l.chat.mu.Unlock()
	return !l.chat.encrypted[channelID] && !l.chat.archived[channelID]
}

func (l *fakeLabels) Places(_ context.Context, labelID uuid.UUID) ([]uuid.UUID, error) {
	l.mu.Lock()
	on := map[uuid.UUID][]uuid.UUID{}
	for k, v := range l.on {
		on[k] = slices.Clone(v)
	}
	l.mu.Unlock()
	var out []uuid.UUID
	for channelID, ids := range on {
		if slices.Contains(ids, labelID) && l.place(channelID) {
			out = append(out, channelID)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

func (l *fakeLabels) PlaceLabels(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	if !l.place(channelID) {
		return nil, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.on[channelID]), nil
}

// takeOff takes a label off a channel.
func (l *fakeLabels) takeOff(channelID, labelID uuid.UUID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.on[channelID] = slices.DeleteFunc(l.on[channelID], func(id uuid.UUID) bool { return id == labelID })
}

// putOn puts a label on a channel.
func (l *fakeLabels) putOn(channelID, labelID uuid.UUID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.on[channelID] = append(l.on[channelID], labelID)
}

// AdmitMember adds an account to a channel, checking no caller, as chat's
// channels part does.
func (c *fakeChat) AdmitMember(_ context.Context, channelID, userID uuid.UUID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.members[channelID] == nil {
		return chat.ErrNotFound
	}
	c.members[channelID][userID] = chat.RoleMember
	return nil
}

// workspace stores an enabled workspace workflow of the label customer,
// written by the admin.
func (w *world) workspace(def string) workflows.Workflow {
	w.t.Helper()
	wf, err := w.defs.Create(w.as(w.admin), workflows.Request{
		Scope: workflows.ScopeWorkspace, LabelID: w.customer, Name: "Flow " + uuid.NewV7().String()[24:], Definition: []byte(def),
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return wf
}

// inChannel are the runs of a workflow in one channel, as the owner, who
// is in every channel, reads them; none where they may not.
func (w *world) inChannel(wf workflows.Workflow, channelID uuid.UUID) []workflows.Run {
	w.t.Helper()
	list, _, err := w.runs.ListIn(w.as(w.owner), wf.ID, channelID, uuid.UUID{}, 50)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		w.t.Fatal(err)
	}
	out := make([]workflows.Run, len(list))
	for i, d := range list {
		out[i] = d.Run
	}
	return out
}

const welcome = `{"trigger":{"kind":"member"},"steps":[{"id":"hi","kind":"post","text":"Welcome {{trigger.member}}"}]}`

// A trigger fires in each labeled channel by itself: each run belongs to
// its channel, and the workflow's account joins it and posts there. An
// encrypted channel is never a place, labeled or not, and a channel
// without the label hears nothing.
func TestAWorkspaceWorkflowRunsInEachLabeledChannel(t *testing.T) {
	w := newWorld(t)
	sealed, plain := uuid.NewV7(), uuid.NewV7()
	w.chat.members[sealed] = map[uuid.UUID]chat.Role{w.owner: chat.RoleOwner}
	w.chat.members[plain] = map[uuid.UUID]chat.Role{w.owner: chat.RoleOwner}
	w.chat.encrypted[sealed] = true
	w.labels.on[sealed] = []uuid.UUID{w.customer}
	wf := w.workspace(welcome)
	for _, c := range []uuid.UUID{w.channel, w.second, sealed, plain} {
		if err := w.runs.MemberAdded(context.Background(), c, w.member); err != nil {
			t.Fatal(err)
		}
	}
	w.work()
	for _, c := range []uuid.UUID{w.channel, w.second} {
		rs := w.inChannel(wf, c)
		if len(rs) != 1 || rs[0].ChannelID != c || rs[0].State != workflows.RunSucceeded {
			t.Errorf("runs in %v: %+v", c, rs)
		}
		if !w.chat.isMember(c, wf.AccountID) {
			t.Errorf("the account is no member of %v", c)
		}
	}
	for _, c := range []uuid.UUID{sealed, plain} {
		if rs := w.inChannel(wf, c); len(rs) != 0 || w.chat.isMember(c, wf.AccountID) {
			t.Errorf("runs in a channel that is no place: %+v", rs)
		}
	}
	posts := w.chat.posted()
	if len(posts) != 2 || posts[0].author != wf.AccountID || posts[1].author != wf.AccountID || posts[0].channel == posts[1].channel {
		t.Errorf("posts: %+v", posts)
	}
}

// A schedule starts one run per labeled channel, each its own job.
func TestAWorkspaceScheduleStartsOneRunPerChannel(t *testing.T) {
	w := newWorld(t)
	wf := w.workspace(`{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[{"id":"say","kind":"post","text":"Report"}]}`)
	for _, after := range []time.Duration{0, time.Hour} {
		w.now = w.now.Add(after)
		if err := w.runs.Round(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if ids := w.store.Enqueued(); len(ids) != 2 {
		t.Fatalf("jobs: %v", ids)
	}
	for _, c := range []uuid.UUID{w.channel, w.second} {
		if rs := w.inChannel(wf, c); len(rs) != 1 || rs[0].Trigger != "schedule" {
			t.Errorf("runs in %v: %+v", c, rs)
		}
	}
}

const sum = `{"trigger":{"kind":"command","command":"sum"},"steps":[
  {"id":"a","kind":"assistant","assistantId":"BOT","instruction":"Summarize {{trigger.text}}"}]}`

// A schedule in 40 labeled channels starts a run in each in one round;
// none pauses, and each assistant step is asked as no person's, so the
// account counts in no one's hour but each channel's.
func TestAWorkspaceScheduleInFortyChannelsPausesNone(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	w.chat.join(w.second, w.bot)
	for range 40 {
		c := uuid.NewV7()
		w.chat.mu.Lock()
		w.chat.members[c] = map[uuid.UUID]chat.Role{w.bot: chat.RoleMember}
		w.chat.mu.Unlock()
		w.labels.mu.Lock()
		w.labels.on[c] = []uuid.UUID{w.customer}
		w.labels.mu.Unlock()
	}
	wf := w.workspace(replaceBot(`{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[
	  {"id":"a","kind":"assistant","assistantId":"BOT","instruction":"Summarize the week"}]}`, w.bot))
	for range 2 {
		if err := w.runs.Round(context.Background()); err != nil {
			t.Fatal(err)
		}
		w.now = w.now.Add(time.Hour)
	}
	w.work()
	wakes := w.chat.woken()
	// The two channels of the world are labeled too.
	if len(wakes) != 42 {
		t.Fatalf("%d wakes", len(wakes))
	}
	for _, r := range wakes {
		if !r.Wake.Unowned {
			t.Fatalf("a step asked as a person's: %+v", r)
		}
	}
	stored, err := w.store.Workflow(context.Background(), wf.ID)
	if err != nil || !stored.Enabled {
		t.Errorf("paused: %+v %v", stored, err)
	}
}

// asTheAccountThere reports whether a workspace workflow's wake is for
// its account, billed to its run's channel, asked by no person, and has
// the assistant act for the account as the run does: in that channel
// alone.
func asTheAccountThere(r wake.Request, account uuid.UUID) bool {
	return r.For == account && r.Wake.BilledChannelID == r.ChannelID && r.Wake.Unowned &&
		r.Person.UserID == account && slices.Equal(r.Person.Channels, []uuid.UUID{r.ChannelID})
}

// Two labeled channels: each counts its own runs with its own limits,
// each pays its own assistant steps, and a billing refusal in one pauses
// the workflow there alone.
func TestEachLabeledChannelHasItsOwnRunsLimitsAndPayer(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	w.chat.join(w.second, w.bot)
	w.chat.join(w.second, w.member)
	w.channelLimits(func(l *workflows.ChannelLimits) { l.Values.RunsPerHour = new(1) })
	wf := w.workspace(replaceBot(sum, w.bot))
	start := func(c uuid.UUID) workflows.Run {
		t.Helper()
		d, err := w.runs.StartIn(w.as(w.member), wf.ID, c, "the week")
		if err != nil {
			t.Fatal(err)
		}
		return d.Run
	}
	first, second := start(w.channel), start(w.channel)
	if first.State != workflows.RunRunning || second.State != workflows.RunSkipped {
		t.Errorf("in channel, past its runs per hour: %s %s", first.State, second.State)
	}
	there, again := start(w.second), start(w.second)
	if there.State != workflows.RunRunning || again.State != workflows.RunRunning {
		t.Errorf("in second, with the workspace's limits: %s %s", there.State, again.State)
	}
	w.work()
	byChannel := map[uuid.UUID][]uuid.UUID{}
	for _, r := range w.chat.woken() {
		if !asTheAccountThere(r, wf.AccountID) {
			t.Errorf("wake %+v: not the account's in its run's channel", r)
		}
		byChannel[r.Wake.BilledChannelID] = append(byChannel[r.Wake.BilledChannelID], r.ReplyID)
	}
	if len(byChannel[w.channel]) != 1 || len(byChannel[w.second]) != 2 {
		t.Fatalf("billed: %v", byChannel)
	}
	w.chat.closeAnswer(byChannel[w.channel][0], "", chat.ProblemNoChannelKey)
	if err := w.runs.AnswerChanged(context.Background(), byChannel[w.channel][0]); err != nil {
		t.Fatal(err)
	}
	w.work()
	here, err := w.defs.List(w.as(w.member), w.channel)
	if err != nil || len(here) != 1 || here[0].Enabled || here[0].PausedReason != workflows.ErrorAssistantLimit {
		t.Errorf("paused in channel: %+v %v", here, err)
	}
	if _, err := w.runs.StartIn(w.as(w.member), wf.ID, w.channel, ""); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a run where it paused: %v", err)
	}
	other, err := w.defs.List(w.as(w.member), w.second)
	if err != nil || len(other) != 1 || !other[0].Enabled {
		t.Errorf("second goes on: %+v %v", other, err)
	}
	if r := start(w.second); r.State == workflows.RunSkipped {
		t.Errorf("a run in second: %s", r.State)
	}
}

// A label taken off a channel mid-run lets the run finish; the channel
// starts no new run.
func TestALabelTakenOffMidRunLetsTheRunFinish(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.admin)
	wf := w.workspace(`{"trigger":{"kind":"member"},"steps":[{"id":"later","kind":"wait","minutes":60},{"id":"say","kind":"post","text":"Still here"}]}`)
	if err := w.runs.MemberAdded(context.Background(), w.channel, w.member); err != nil {
		t.Fatal(err)
	}
	w.work()
	w.labels.takeOff(w.channel, w.customer)
	w.now = w.now.Add(time.Hour)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.work()
	if err := w.runs.MemberAdded(context.Background(), w.channel, w.other); err != nil {
		t.Fatal(err)
	}
	w.work()
	list, _, err := w.runs.List(w.as(w.admin), wf.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != 1 || list[0].State != workflows.RunSucceeded {
		t.Errorf("runs: %+v %v", list, err)
	}
	if posts := w.chat.posted(); len(posts) != 1 || posts[0].channel != w.channel {
		t.Errorf("posts: %+v", posts)
	}
	if listed, err := w.defs.List(w.as(w.member), w.channel); err != nil || len(listed) != 0 {
		t.Errorf("the channel's list: %+v %v", listed, err)
	}
}

// The workflow's account leaves a channel that lost the label once its
// last run there ended, and forgets it was there (docs/explanation/workflows.md, "Identity");
// with the label back it joins again on the next run.
func TestTheAccountLeavesAChannelWithoutTheLabelAfterItsLastRun(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	w.chat.join(w.channel, w.admin)
	wf := w.workspace(replaceBot(sum, w.bot))
	d, err := w.runs.StartIn(w.as(w.member), wf.ID, w.channel, "the week")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if !w.chat.isMember(w.channel, wf.AccountID) {
		t.Fatal("the account did not join")
	}
	w.labels.takeOff(w.channel, w.customer)
	if err := w.runs.PlaceChanged(context.Background(), w.channel); err != nil {
		t.Fatal(err)
	}
	if !w.chat.isMember(w.channel, wf.AccountID) {
		t.Error("the account left while its run was open")
	}
	reply := w.chat.woken()[0].ReplyID
	w.chat.closeAnswer(reply, "Summed up.", "")
	if err := w.runs.AnswerChanged(context.Background(), reply); err != nil {
		t.Fatal(err)
	}
	w.work()
	if got, err := w.runs.Get(w.as(w.admin), d.ID); err != nil || !got.State.Ended() {
		t.Fatalf("the run: %+v %v", got.Run, err)
	}
	places, err := w.store.AccountPlaces(context.Background(), wf.AccountID)
	if err != nil || w.chat.isMember(w.channel, wf.AccountID) || slices.Contains(places, w.channel) {
		t.Errorf("after the last run ended: member %v, places %v %v", w.chat.isMember(w.channel, wf.AccountID), places, err)
	}
	w.labels.putOn(w.channel, w.customer)
	if _, err := w.runs.StartIn(w.as(w.member), wf.ID, w.channel, "again"); err != nil {
		t.Fatal(err)
	}
	w.work()
	if !w.chat.isMember(w.channel, wf.AccountID) {
		t.Error("the account did not join again")
	}
}

// A channel that loses the label while no run is open there loses the
// workflow's account at once; a channel that keeps it keeps the account.
func TestTheAccountLeavesWhenTheLabelComesOffWithNoRunOpen(t *testing.T) {
	w := newWorld(t)
	wf := w.workspace(welcome)
	for _, c := range []uuid.UUID{w.channel, w.second} {
		if err := w.runs.MemberAdded(context.Background(), c, w.other); err != nil {
			t.Fatal(err)
		}
	}
	w.work()
	w.labels.takeOff(w.channel, w.customer)
	for _, c := range []uuid.UUID{w.channel, w.second} {
		if err := w.runs.PlaceChanged(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
	if w.chat.isMember(w.channel, wf.AccountID) || !w.chat.isMember(w.second, wf.AccountID) {
		t.Errorf("member of the unlabeled %v, of the labeled %v",
			w.chat.isMember(w.channel, wf.AccountID), w.chat.isMember(w.second, wf.AccountID))
	}
	places, err := w.store.AccountPlaces(context.Background(), wf.AccountID)
	if err != nil || !slices.Equal(places, []uuid.UUID{w.second}) {
		t.Errorf("places %v %v", places, err)
	}
}

// A run whose account is already in its channel records the place too:
// a leave that forgot the place while a join re-admitted the account
// leaves no member the workflow does not track (and so never takes out).
func TestARunRecordsThePlaceOfAnAccountAlreadyThere(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	w.chat.join(w.channel, w.admin)
	wf := w.workspace(replaceBot(sum, w.bot))
	if _, err := w.runs.StartIn(w.as(w.member), wf.ID, w.channel, "the week"); err != nil {
		t.Fatal(err)
	}
	w.work()
	if err := w.store.LeavePlace(context.Background(), wf.AccountID, w.channel); err != nil {
		t.Fatal(err)
	}
	if _, err := w.runs.StartIn(w.as(w.member), wf.ID, w.channel, "again"); err != nil {
		t.Fatal(err)
	}
	w.work()
	places, err := w.store.AccountPlaces(context.Background(), wf.AccountID)
	if err != nil || !w.chat.isMember(w.channel, wf.AccountID) || !slices.Contains(places, w.channel) {
		t.Errorf("member %v, places %v %v", w.chat.isMember(w.channel, wf.AccountID), places, err)
	}
}

// Once the account is in a channel and the place is recorded, a message
// heard there and a run's steps take no place lock and write nothing:
// only a join, or a member whose place was forgotten, does.
func TestAKnownPlaceTakesNoLock(t *testing.T) {
	w := newWorld(t)
	w.workspace(`{"trigger":{"kind":"message","words":["help"]},"steps":[
	  {"id":"echo","kind":"post","thread":"trigger","text":"Got it"}]}`)
	first := w.chat.message(w.channel, w.member, "I need help", identity.KindPerson)
	if err := w.runs.MessagePosted(context.Background(), w.channel, first); err != nil {
		t.Fatal(err)
	}
	w.work()
	joined := w.store.PlaceLocks()
	if joined == 0 {
		t.Fatal("the account joined without the place's lock")
	}
	for _, text := range []string{"all fine", "more help"} {
		id := w.chat.message(w.channel, w.member, text, identity.KindPerson)
		if err := w.runs.MessagePosted(context.Background(), w.channel, id); err != nil {
			t.Fatal(err)
		}
	}
	w.work()
	if got := w.store.PlaceLocks(); got != joined || len(w.chat.posted()) != 2 {
		t.Errorf("place locks %d after the join's %d, posts %d", got, joined, len(w.chat.posted()))
	}
}

// A workspace workflow has no owner to change: a new version an admin
// writes ends none of its open runs (no ErrorOwnerChanged, which would
// end them past the account's leaving), and its account stays where a
// run is open.
func TestANewVersionOfAWorkspaceWorkflowKeepsItsRunsAndAccount(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	w.chat.join(w.channel, w.admin)
	wf := w.workspace(replaceBot(sum, w.bot))
	d, err := w.runs.StartIn(w.as(w.member), wf.ID, w.channel, "the week")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	updated, err := w.defs.Update(w.as(w.admin), wf.ID, workflows.Change{Version: wf.Version, Definition: []byte(replaceBot(sum, w.bot))})
	if err != nil || updated.OwnerID != (uuid.UUID{}) || updated.Version != wf.Version+1 {
		t.Fatalf("update: %+v %v", updated, err)
	}
	got, err := w.runs.Get(w.as(w.admin), d.ID)
	if err != nil || got.State.Ended() || !w.chat.isMember(w.channel, wf.AccountID) {
		t.Errorf("after a new version: run %+v %v, member %v", got.Run, err, w.chat.isMember(w.channel, wf.AccountID))
	}
}

// An archived channel is no place, as one without the label: the
// workflow's account leaves it once no run is open there (chat's
// channel.updated), and keeps the channels that stay places.
func TestTheAccountLeavesAnArchivedChannel(t *testing.T) {
	w := newWorld(t)
	wf := w.workspace(welcome)
	for _, c := range []uuid.UUID{w.channel, w.second} {
		if err := w.runs.MemberAdded(context.Background(), c, w.other); err != nil {
			t.Fatal(err)
		}
	}
	w.work()
	w.chat.mu.Lock()
	w.chat.archived[w.channel] = true
	w.chat.mu.Unlock()
	for _, c := range []uuid.UUID{w.channel, w.second} {
		if err := w.runs.PlaceChanged(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
	if w.chat.isMember(w.channel, wf.AccountID) || !w.chat.isMember(w.second, wf.AccountID) {
		t.Errorf("member of the archived %v, of the other %v",
			w.chat.isMember(w.channel, wf.AccountID), w.chat.isMember(w.second, wf.AccountID))
	}
}

// A run acts only in its own channel: the workflow's one account is a
// member of every labeled channel, but each run's principal reaches its
// channel alone, so even a stored version that named another channel
// (which validation refuses) cannot act there.
func TestARunInOneChannelCannotActInAnother(t *testing.T) {
	w := newWorld(t)
	wf := w.workspace(welcome)
	for _, channelID := range []uuid.UUID{w.channel, w.second} {
		if err := w.runs.MemberAdded(context.Background(), channelID, w.other); err != nil {
			t.Fatal(err)
		}
	}
	w.work()
	if posts := w.chat.posted(); len(posts) != 2 {
		t.Fatalf("the account joined both: %+v", posts)
	}
	stored, err := w.store.Workflow(context.Background(), wf.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := stored
	next.Version++
	next.Definition = []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"hi","kind":"post","place":"` + w.second.String() + `","text":"Elsewhere"}]}`)
	err = w.store.Update(context.Background(), next, stored, true, w.admin, workflows.Event{})
	if err != nil {
		t.Fatal(err)
	}
	err = w.runs.MemberAdded(context.Background(), w.channel, w.member)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	for _, p := range w.chat.posted() {
		if p.text == "Elsewhere" {
			t.Errorf("a run in %v posted in %v", w.channel, p.channel)
		}
	}
}

// A workspace workflow does not pause with a person; its account disabled
// pauses it everywhere as accountLost.
func TestADisabledAccountPausesAWorkspaceWorkflow(t *testing.T) {
	w := newWorld(t)
	wf := w.workspace(welcome)
	w.accounts.disable(w.admin) // who wrote it
	if err := w.runs.MemberAdded(context.Background(), w.channel, w.member); err != nil {
		t.Fatal(err)
	}
	w.work()
	if rs := w.inChannel(wf, w.channel); len(rs) != 1 || rs[0].State != workflows.RunSucceeded {
		t.Fatalf("without the admin who wrote it: %+v", rs)
	}
	if err := w.runs.MemberAdded(context.Background(), w.channel, w.other); err != nil {
		t.Fatal(err)
	}
	w.accounts.disable(wf.AccountID)
	w.work()
	rs := w.inChannel(wf, w.channel)
	if len(rs) != 2 || rs[0].State != workflows.RunFailed || rs[0].Error != workflows.ErrorAccountLost {
		t.Errorf("the run: %+v", rs)
	}
	got, err := w.defs.Get(w.as(w.admin), wf.ID)
	if err != nil || got.Enabled || got.PausedReason != workflows.ErrorAccountLost {
		t.Errorf("the workflow: %+v %v", got, err)
	}
}

// A labeled channel's people, its owners too, see the workflow's runs
// there without their data, which only the admins, who manage them, see;
// all its runs are the admins'. A run stays theirs to see once the label
// comes off, as it finishes.
func TestAChannelsPeopleSeeTheWorkspaceWorkflowsRunsThere(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.admin)
	wf := w.workspace(welcome)
	if err := w.runs.MemberAdded(context.Background(), w.channel, w.other); err != nil {
		t.Fatal(err)
	}
	w.work()
	for _, id := range []uuid.UUID{w.member, w.owner} {
		got, _, err := w.runs.ListIn(w.as(id), wf.ID, w.channel, uuid.UUID{}, 10)
		if err != nil || len(got) != 1 || got[0].Data != nil {
			t.Errorf("a member or an owner: %+v %v", got, err)
		}
	}
	admin, _, err := w.runs.ListIn(w.as(w.admin), wf.ID, w.channel, uuid.UUID{}, 10)
	if err != nil || len(admin) != 1 || admin[0].Data == nil {
		t.Fatalf("an admin: %+v %v", admin, err)
	}
	if _, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("all runs for an owner: %v", err)
	}
	w.labels.takeOff(w.channel, w.customer)
	if _, err := w.runs.Get(w.as(w.member), admin[0].ID); err != nil {
		t.Errorf("a member reads the run after the label came off: %v", err)
	}
	if got, _, err := w.runs.ListIn(w.as(w.admin), wf.ID, w.channel, uuid.UUID{}, 10); err != nil || len(got) != 1 {
		t.Errorf("an admin lists the runs after the label came off: %+v %v", got, err)
	}
}

// An owner of the run's channel cannot cancel a workspace workflow's run,
// even after the label came off; an admin can.
func TestOnlyAdminsCancelAWorkspaceWorkflowsRun(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.admin)
	w.chat.join(w.channel, w.bot)
	wf := w.workspace(replaceBot(sum, w.bot))
	d, err := w.runs.StartIn(w.as(w.member), wf.ID, w.channel, "the week")
	if err != nil {
		t.Fatal(err)
	}
	w.labels.takeOff(w.channel, w.customer)
	if _, err := w.runs.Cancel(w.as(w.owner), d.ID); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("the channel's owner cancels: %v", err)
	}
	got, err := w.runs.Cancel(w.as(w.admin), d.ID)
	if err != nil || got.State != workflows.RunCanceled {
		t.Errorf("an admin cancels after the label came off: %+v %v", got.Run, err)
	}
}

// A failed run in a channel that lost the label is not retried there:
// a retry would act anew where the owners withdrew the workflow.
func TestARunIsNotRetriedInAChannelThatLostTheLabel(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.admin)
	w.chat.join(w.channel, w.bot)
	wf := w.workspace(replaceBot(sum, w.bot))
	d, err := w.runs.StartIn(w.as(w.member), wf.ID, w.channel, "the week")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	reply := w.chat.woken()[0].ReplyID
	w.chat.closeAnswer(reply, "", chat.ProblemUnavailable)
	if err := w.runs.AnswerChanged(context.Background(), reply); err != nil {
		t.Fatal(err)
	}
	w.work()
	if got, err := w.runs.Get(w.as(w.admin), d.ID); err != nil || got.State != workflows.RunFailed {
		t.Fatalf("the run: %+v %v", got.Run, err)
	}
	w.labels.takeOff(w.channel, w.customer)
	if _, err := w.runs.Retry(w.as(w.admin), d.ID); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("retried without the label: %v", err)
	}
	w.labels.putOn(w.channel, w.customer)
	if got, err := w.runs.Retry(w.as(w.admin), d.ID); err != nil || got.State.Ended() {
		t.Errorf("retried with the label back: %+v %v", got.Run, err)
	}
}

func replaceBot(def string, bot uuid.UUID) string {
	return strings.Replace(def, "BOT", bot.String(), 1)
}
