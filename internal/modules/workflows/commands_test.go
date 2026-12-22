// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

func command(name string) string {
	return `{"trigger":{"kind":"command","command":"` + name + `"},"steps":[{"id":"say","kind":"post","text":"Hi"}]}`
}

// A workflow's command may not be a built-in's, which the menu lists and
// runs first: storing it is refused with a problem at the command.
func TestAWorkflowCommandIsNoBuiltinsName(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"poll", "remind", "topic"} {
		_, err := w.s.Create(w.as(w.owner), w.request(command(name)))
		var invalid *workflows.Invalid
		if !errors.As(err, &invalid) || !slices.ContainsFunc(invalid.Problems, func(p workflows.Problem) bool {
			return p.Path == "/definition/trigger/command" && p.Code == "commandBuiltin"
		}) {
			t.Errorf("/%s: %v", name, err)
		}
	}
	if _, err := w.s.Create(w.as(w.owner), w.request(command("standup"))); err != nil {
		t.Errorf("/standup: %v", err)
	}
}

// What changes a workflow with a command tells the composers' menus with
// its event: storing, changing, disabling and deleting it, and a new
// version that drops the command; a workflow without one does not.
func TestAChangeOfACommandWorkflowTellsTheMenus(t *testing.T) {
	w := newWorld(t)
	commands := func() []bool {
		var out []bool
		for _, e := range w.store.Events() {
			out = append(out, e.Commands)
		}
		return out
	}
	plain, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	r := w.request(command("standup"))
	r.Name = "Standup"
	standup, err := w.s.Create(w.as(w.owner), r)
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.s.Update(w.as(w.owner), standup.ID, workflows.Change{Version: 1, Enabled: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.s.Update(w.as(w.owner), standup.ID, workflows.Change{Version: 1, Enabled: new(true), Definition: []byte(w.welcome())})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.Delete(w.as(w.owner), plain.ID); err != nil {
		t.Fatal(err)
	}
	got := commands()
	if !slices.Equal(got, []bool{false, true, true, true, false}) {
		t.Errorf("events tell the menus: %v", got)
	}
}

// refused reports whether err refuses a request with code at the command.
func refused(err error, code string) bool {
	var invalid *workflows.Invalid
	return errors.As(err, &invalid) && slices.ContainsFunc(invalid.Problems, func(p workflows.Problem) bool {
		return p.Path == "/definition/trigger/command" && string(p.Code) == code
	})
}

// A command another source lists before the workflows (an integration's,
// an assistant's, /gif) is refused as a built-in's is, in either scope.
func TestAWorkflowCommandIsNoOtherSourcesName(t *testing.T) {
	w := newWorld(t)
	_, err := w.s.Create(w.as(w.owner), w.request(command("ask")))
	if !refused(err, "commandTaken") {
		t.Errorf("a channel's /ask: %v", err)
	}
	_, err = w.s.Create(w.as(w.admin), w.workspace(command("gif")))
	if !refused(err, "commandTaken") {
		t.Errorf("a workspace /gif: %v", err)
	}
	v, err := w.s.Validate(w.as(w.owner), w.request(command("ask")))
	if err != nil || len(v.Problems) != 1 || v.Problems[0].Code != "commandTaken" {
		t.Errorf("validated: %+v %v", v.Problems, err)
	}
}

// Two enabled workflows of a channel never share a command, nor two
// enabled workspace workflows: the menu would run only the first. A
// disabled one gives way until it is enabled again; another channel's
// workflow and a new version of the workflow itself do not count.
func TestTwoEnabledWorkflowsNeverShareACommand(t *testing.T) {
	w := newWorld(t)
	first := w.request(command("standup"))
	first.Name = "Standup"
	standup, err := w.s.Create(w.as(w.owner), first)
	if err != nil {
		t.Fatal(err)
	}
	second := w.request(command("standup"))
	second.Name = "Another standup"
	_, err = w.s.Create(w.as(w.owner), second)
	if !refused(err, "commandTaken") {
		t.Errorf("the same channel: %v", err)
	}
	elsewhere := second
	elsewhere.ChannelID = w.other
	_, err = w.s.Create(w.as(w.admin), elsewhere)
	if err != nil {
		t.Errorf("another channel: %v", err)
	}
	_, err = w.s.Update(w.as(w.owner), standup.ID, workflows.Change{Version: 1, Definition: []byte(command("standup"))})
	if err != nil {
		t.Errorf("a new version of itself: %v", err)
	}
	_, err = w.s.Update(w.as(w.owner), standup.ID, workflows.Change{Version: 2, Enabled: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.s.Create(w.as(w.owner), second)
	if err != nil {
		t.Errorf("while the first is disabled: %v", err)
	}
	_, err = w.s.Update(w.as(w.owner), standup.ID, workflows.Change{Version: 2, Enabled: new(true)})
	if !refused(err, "commandTaken") {
		t.Errorf("enabling the first again: %v", err)
	}
	report := w.workspace(command("report"))
	if _, err := w.s.Create(w.as(w.admin), report); err != nil {
		t.Fatal(err)
	}
	report.Name, report.Enabled = "Another report", new(false)
	other, err := w.s.Create(w.as(w.admin), report)
	if err != nil {
		t.Fatalf("a disabled workspace workflow: %v", err)
	}
	_, err = w.s.Update(w.as(w.admin), other.ID, workflows.Change{Version: 1, Enabled: new(true)})
	if !refused(err, "commandTaken") {
		t.Errorf("enabling a second workspace /report: %v", err)
	}
}

// A channel's own workflow comes before a workspace workflow its label
// brings, so the admins' overview says in how many channels the
// workspace workflow's command is taken.
func TestTheOverviewSaysWhereAWorkspaceCommandIsTaken(t *testing.T) {
	w := newWorld(t)
	report, err := w.s.Create(w.as(w.admin), w.workspace(command("report")))
	if err != nil {
		t.Fatal(err)
	}
	plain := w.workspace(report2)
	plain.Name = "Plain report"
	if _, err := w.s.Create(w.as(w.admin), plain); err != nil {
		t.Fatal(err)
	}
	own := w.request(command("report"))
	own.Name = "Our report"
	if _, err := w.s.Create(w.as(w.owner), own); err != nil {
		t.Fatalf("a channel's own /report: %v", err)
	}
	// A channel without the label does not count.
	unlabeled := own
	unlabeled.ChannelID = uuid.NewV7()
	w.chat[[2]uuid.UUID{unlabeled.ChannelID, w.owner}] = chat.ChannelView{Role: chat.RoleOwner}
	if _, err := w.s.Create(w.as(w.owner), unlabeled); err != nil {
		t.Fatal(err)
	}
	// Nor does a private channel with the label the admin is not in: the
	// overview keeps chat's privacy.
	private := own
	private.ChannelID = uuid.NewV7()
	w.chat[[2]uuid.UUID{private.ChannelID, w.owner}] = chat.ChannelView{Role: chat.RoleOwner}
	w.labeled[private.ChannelID] = []uuid.UUID{w.customer}
	if _, err := w.s.Create(w.as(w.owner), private); err != nil {
		t.Fatal(err)
	}
	list, _, err := w.s.ListWorkspace(w.as(w.admin), "", 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("overview: %+v %v", list, err)
	}
	for _, got := range list {
		want := 0
		if got.ID == report.ID {
			want = 1
		}
		if got.CommandTakenIn != want {
			t.Errorf("%s: taken in %d, want %d", got.Name, got.CommandTakenIn, want)
		}
	}
}

const report2 = `{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[{"id":"tell","kind":"post","text":"Report"}]}`

// Turning a workspace workflow with a command on again resumes it in the
// channels it paused in, and their events tell the menus: the command is
// back there only once the pause is gone.
func TestResumingAWorkspaceCommandEverywhereTellsTheMenus(t *testing.T) {
	w := newWorld(t)
	report, err := w.s.Create(w.as(w.admin), w.workspace(command("report")))
	if err != nil {
		t.Fatal(err)
	}
	err = w.s.Pause(context.Background(), report.InChannel(w.channel), workflows.PauseFailures, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	before := len(w.store.Events())
	_, err = w.s.Update(w.as(w.admin), report.ID, workflows.Change{Version: 1, Enabled: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	events := w.store.Events()[before:]
	resumed := slices.IndexFunc(events, func(e workflows.Event) bool { return e.ChannelID == w.channel })
	if resumed < 0 || !events[resumed].Commands {
		t.Errorf("the resume's event: %+v", events)
	}
}

// A disabled workflow keeps its command, which another source may take
// meanwhile (an integration registered then): turning it on again is
// refused, in either scope.
func TestEnablingAWorkflowWhoseCommandAnotherSourceTookIsRefused(t *testing.T) {
	w := newWorld(t)
	r := w.workspace(command("deploy"))
	r.Enabled = new(false)
	space, err := w.s.Create(w.as(w.admin), r)
	if err != nil {
		t.Fatal(err)
	}
	*w.others = append(*w.others, "deploy")
	_, err = w.s.Update(w.as(w.admin), space.ID, workflows.Change{Version: 1, Enabled: new(true)})
	if !refused(err, "commandTaken") {
		t.Errorf("enabling: %v", err)
	}
}

// A channel's workflow whose command another source took later (an
// integration registered then, which the menu runs first) says so in the
// channel's list and when read; another workflow does not.
func TestAChannelsWorkflowSaysWhenAnotherCommandTookItsName(t *testing.T) {
	w := newWorld(t)
	r := w.request(command("deploy"))
	r.Name = "Deploy"
	deploy, err := w.s.Create(w.as(w.owner), r)
	if err != nil {
		t.Fatal(err)
	}
	r = w.request(command("standup"))
	r.Name = "Standup"
	if _, err := w.s.Create(w.as(w.owner), r); err != nil {
		t.Fatal(err)
	}
	*w.others = append(*w.others, "deploy")
	list, err := w.s.List(w.as(w.owner), w.channel)
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	for _, got := range list {
		if got.CommandShadowed != (got.ID == deploy.ID) {
			t.Errorf("%s: shadowed %v", got.Name, got.CommandShadowed)
		}
	}
	got, err := w.s.Get(w.as(w.owner), deploy.ID)
	if err != nil || !got.CommandShadowed {
		t.Errorf("read: %v %v", got.CommandShadowed, err)
	}
}

// A command that works everywhere meets every channel's workflows: one
// of a channel beside it would never run there, so it is refused, and
// one of a channel keeps an everywhere workflow from taking its name.
func TestACommandThatWorksEverywhereTakesItsNameInEveryChannel(t *testing.T) {
	w := newWorld(t)
	deploy := w.workspace(`{"trigger":{"kind":"command","command":"deploy","everywhere":true},"steps":[{"id":"say","kind":"post","text":"Hi"}]}`)
	if _, err := w.s.Create(w.as(w.admin), deploy); err != nil {
		t.Fatal(err)
	}
	mine := w.request(command("deploy"))
	_, err := w.s.Create(w.as(w.owner), mine)
	if !refused(err, "commandTaken") {
		t.Errorf("a channel's /deploy beside the everywhere one: %v", err)
	}
	theirs := w.request(command("status"))
	if _, err := w.s.Create(w.as(w.owner), theirs); err != nil {
		t.Fatal(err)
	}
	status := w.workspace(`{"trigger":{"kind":"command","command":"status","everywhere":true},"steps":[{"id":"say","kind":"post","text":"Hi"}]}`)
	_, err = w.s.Create(w.as(w.admin), status)
	if !refused(err, "commandTaken") {
		t.Errorf("an everywhere /status beside a channel's: %v", err)
	}
}
