// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"errors"
	"slices"
	"testing"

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
	if got := commands(); !slices.Equal(got, []bool{false, true, true, true, false}) {
		t.Errorf("events tell the menus: %v", got)
	}
}
