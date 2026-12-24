// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// own is a person's workflow that posts in the channel on a
// schedule and asks an agent there, paid by its owner.
func (w world) own(name string) workflows.Request {
	return workflows.Request{Scope: workflows.ScopePerson, Name: name, Definition: []byte(`{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[
	  {"id":"sum","kind":"agent","agentId":"` + w.bot.String() + `","place":"` + w.channel.String() + `","instruction":"Sum up the day."},
	  {"id":"say","kind":"post","place":"` + w.channel.String() + `","text":"Done."}]}`)}
}

func TestAPersonsWorkflowIsTheirsAlone(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.own("Digest"))
	if err != nil {
		t.Fatal(err)
	}
	if !created.Personal() || created.OwnerID != w.owner || created.ChannelID != (uuid.UUID{}) || !created.Manageable {
		t.Errorf("created: %+v", created)
	}
	mine, err := w.s.ListOwn(w.as(w.owner))
	if err != nil || len(mine) != 1 || mine[0].ID != created.ID || !mine[0].Manageable {
		t.Errorf("the owner's own: %+v %v", mine, err)
	}
	theirs, err := w.s.ListOwn(w.as(w.member))
	if err != nil || len(theirs) != 0 {
		t.Errorf("another person's own: %+v %v", theirs, err)
	}
	for name, id := range map[string]uuid.UUID{"an admin": w.admin, "a member": w.member} {
		if _, err := w.s.Get(w.as(id), created.ID); !errors.Is(err, workflows.ErrNotFound) {
			t.Errorf("%s read it: %v", name, err)
		}
		if _, err := w.s.Update(w.as(id), created.ID, workflows.Change{Version: 1, Enabled: new(false)}); !errors.Is(err, workflows.ErrNotFound) {
			t.Errorf("%s changed it: %v", name, err)
		}
		if err := w.s.Delete(w.as(id), created.ID); !errors.Is(err, workflows.ErrNotFound) {
			t.Errorf("%s deleted it: %v", name, err)
		}
	}
	overview, _, err := w.s.ListAll(w.as(w.admin), "", 50)
	if err != nil || slices.ContainsFunc(overview, func(o workflows.Workflow) bool { return o.ID == created.ID }) {
		t.Errorf("the admins' overview: %+v %v", overview, err)
	}
	events := w.store.Events()
	if len(events) != 1 || events[0].PersonID != w.owner || events[0].ChannelID != (uuid.UUID{}) || events[0].Topic() != "user:"+w.owner.String() {
		t.Errorf("events: %+v", events)
	}
	changed, err := w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: 1, Name: new("Evening digest")})
	if err != nil || changed.Name != "Evening digest" || changed.OwnerID != w.owner {
		t.Errorf("the owner renamed it: %+v %v", changed, err)
	}
}

// A person's second workflow of a name gets a number, within the longest
// name; a channel's is refused, as storing it would be.
func TestATakenNameIsNumberedForAPersonAndRefusedInAChannel(t *testing.T) {
	w := newWorld(t)
	long := strings.Repeat("x", workflows.MaxNameLen)
	for _, name := range []string{"Digest", "Digest (2)", long} {
		if _, err := w.s.Create(w.as(w.owner), w.own(name)); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{
		"Plan": "Plan", " Digest ": "Digest (4)", long: long[4:] + " (2)", "y" + long: "y" + long[1:],
	} {
		got, err := w.s.MayCreate(w.as(w.owner), w.own(name), "Digest (3)")
		if err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", name, got, err, want)
		}
	}
	r := w.request(w.welcome())
	if _, err := w.s.Create(w.as(w.owner), r); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.MayCreate(w.as(w.owner), r); !errors.Is(err, workflows.ErrNameTaken) {
		t.Errorf("a channel's taken name: %v", err)
	}
	r.Name = "Retro"
	if _, err := w.s.MayCreate(w.as(w.owner), r, "Retro"); !errors.Is(err, workflows.ErrNameTaken) {
		t.Errorf("a name taken beside it: %v", err)
	}
	if _, err := w.s.MayCreate(w.as(w.member), r); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
}

func TestAPersonsWorkflowNamesItsPlacesAndIsPaidByThem(t *testing.T) {
	w := newWorld(t)
	got, err := w.s.Validate(w.as(w.owner), w.own("Digest"))
	if err != nil || len(got.Problems) != 0 {
		t.Fatalf("valid: %+v %v", got.Problems, err)
	}
	if !slices.Equal(got.Places, []uuid.UUID{w.channel}) || len(got.Payers) != 1 || got.Payers[0].Side != workflows.SidePersonal ||
		got.Payers[0].ChannelID != (uuid.UUID{}) {
		t.Errorf("places %v, payers %+v", got.Places, got.Payers)
	}
	def := []byte(`{"trigger":{"kind":"command","command":"hello"},"steps":[
	  {"id":"say","kind":"post","text":"Hello."}]}`)
	r := workflows.Request{Scope: workflows.ScopePerson, ChannelID: w.channel, Name: "Hello", Definition: def}
	got, err = w.s.Validate(w.as(w.owner), r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/channelId", "/definition/trigger/command", "/definition/steps/0/place"} {
		if !slices.ContainsFunc(got.Problems, func(p workflows.Problem) bool { return p.Path == want }) {
			t.Errorf("no problem at %s: %+v", want, got.Problems)
		}
	}
	if _, err := w.s.Create(w.as(w.bot), w.own("Bot's")); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("an assistant created its own: %v", err)
	}
	keyed := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleMember, Channels: []uuid.UUID{w.channel}})
	if _, err := w.s.Create(keyed, w.own("Keyed")); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a key limited to channels created one: %v", err)
	}
	guest := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.member, Role: identity.RoleGuest})
	if _, err := w.s.Create(guest, w.own("Guest's")); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a guest created one: %v", err)
	}
	if _, err := w.s.ListOwn(guest); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a guest listed their own: %v", err)
	}
}

func TestAPersonHoldsThePolicysWorkflowsAndLosesThemWithTheAccount(t *testing.T) {
	w := newWorld(t)
	// Its own limit, not a channel's.
	w.setPolicy(t, func(p *workflows.Policy) { p.WorkflowsPerPerson = 3 })
	for i := range 3 {
		if _, err := w.s.Create(w.as(w.owner), w.own("Digest "+string(rune('a'+i)))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.s.Create(w.as(w.owner), w.own("One more")); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("past the limit: %v", err)
	}
	if _, err := w.s.Create(w.as(w.member), w.own("Digest")); err != nil {
		t.Errorf("another person's first: %v", err)
	}
	data, err := w.s.PersonalData(t.Context(), w.owner)
	if err != nil || len(data.Workflows) != 3 || len(data.Workflows[0].Definition) == 0 {
		t.Errorf("the export holds %d of them (%v)", len(data.Workflows), err)
	}
	if err := w.s.ErasePerson(t.Context(), w.owner); err != nil {
		t.Fatal(err)
	}
	left, err := w.s.ListOwn(w.as(w.owner))
	if err != nil || len(left) != 0 {
		t.Errorf("after the erasure: %d left (%v)", len(left), err)
	}
	if n := countOf(w.audit.actions(), audit.WorkflowDeleted); n != 3 {
		t.Errorf("audited %d deletes", n)
	}
	if others, err := w.s.ListOwn(w.as(w.member)); err != nil || len(others) != 1 {
		t.Errorf("another person's after the erasure: %+v %v", others, err)
	}
}

func countOf(actions []audit.Action, a audit.Action) int {
	n := 0
	for _, x := range actions {
		if x == a {
			n++
		}
	}
	return n
}

// An admin turns people's own workflows off: none is created, written,
// enabled or started then; the ones there stay for their persons to read
// and delete.
func TestAnAdminTurnsPeoplesOwnWorkflowsOff(t *testing.T) {
	w := newWorld(t)
	mine, err := w.s.Create(w.as(w.owner), w.own("Digest"))
	if err != nil {
		t.Fatal(err)
	}
	w.setPolicy(t, func(p *workflows.Policy) { p.PersonWorkflows = false })
	_, err = w.s.Create(w.as(w.owner), w.own("Another"))
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("created while off: %v", err)
	}
	off, err := w.s.Update(w.as(w.owner), mine.ID, workflows.Change{Version: 1, Enabled: new(false)})
	if err != nil {
		t.Fatalf("turning its own off while off: %v", err)
	}
	_, err = w.s.Update(w.as(w.owner), mine.ID, workflows.Change{Version: off.Version, Enabled: new(true)})
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("enabled while off: %v", err)
	}
	if _, err := w.s.Get(w.as(w.owner), mine.ID); err != nil {
		t.Errorf("read while off: %v", err)
	}
	if err := w.s.Delete(w.as(w.owner), mine.ID); err != nil {
		t.Errorf("deleted while off: %v", err)
	}
}

// A recurring task copied paused for review waits in its person's
// Waiting for you list until they enable or delete it, and each change
// of it tells that list.
func TestACopiedTaskWaitsForItsPersonsReview(t *testing.T) {
	w := newWorld(t)
	copied := func(name string) workflows.Workflow {
		t.Helper()
		c := workflows.Workflow{
			ID: uuid.NewV7(), Scope: workflows.ScopePerson, OwnerID: w.owner, Name: name, Definition: w.own(name).Definition,
			CreatedAt: time.Now(), PausedReason: workflows.ErrorReview,
		}
		if _, err := w.store.InsertCopy(t.Context(), workflows.Copy{Workflow: c}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	report, digest := copied("Report"), copied("Digest")
	got, err := w.s.Reviewing(w.as(w.owner), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(got) != 2 || got[0].WorkflowID != report.ID || got[0].Name != "Report" {
		t.Fatalf("the person's: %+v %v", got, err)
	}
	if theirs, err := w.s.Reviewing(w.as(w.member), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10); err != nil || len(theirs) != 0 {
		t.Errorf("another person's: %+v %v", theirs, err)
	}
	if here, err := w.s.Reviewing(w.as(w.owner), w.channel, time.Time{}, uuid.UUID{}, 10); err != nil || len(here) != 0 {
		t.Errorf("a channel's: %+v %v", here, err)
	}
	if _, err := w.s.ReviewingOne(w.as(w.member), report.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("another person reads it: %v", err)
	}
	before := len(w.store.Events())
	if _, err := w.s.Update(w.as(w.owner), report.ID, workflows.Change{Version: 1, Enabled: new(true)}); err != nil {
		t.Fatal(err)
	}
	if err := w.s.Delete(w.as(w.owner), digest.ID); err != nil {
		t.Fatal(err)
	}
	events := w.store.Events()[before:]
	if len(events) != 2 || !events[0].Review || !events[1].Review {
		t.Errorf("events %+v; want both to tell the Waiting for you list", events)
	}
	if left, err := w.s.Reviewing(w.as(w.owner), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10); err != nil || len(left) != 0 {
		t.Errorf("after enabling and deleting: %+v %v", left, err)
	}
}

// An agent step reads a channel beside its place only in a person's own
// workflow, a channel the person reads; a channel's workflow may not.
func TestOnlyAPersonsAgentStepReadsAChannel(t *testing.T) {
	w := newWorld(t)
	def := []byte(`{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[
	  {"id":"sum","kind":"agent","agentId":"` + w.bot.String() + `",
	  "place":"` + w.channel.String() + `","reads":"` + w.channel.String() + `","instruction":"Sum up the day."}]}`)
	got, err := w.s.Validate(w.as(w.owner), workflows.Request{Scope: workflows.ScopePerson, Name: "Digest", Definition: def})
	if err != nil || len(got.Problems) != 0 {
		t.Fatalf("a person's: %+v %v", got.Problems, err)
	}
	got, err = w.s.Validate(w.as(w.owner), workflows.Request{Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Digest", Definition: def})
	if err != nil || !slices.ContainsFunc(got.Problems, func(p workflows.Problem) bool { return p.Path == "/definition/steps/0/reads" }) {
		t.Errorf("a channel's: %+v %v", got.Problems, err)
	}
}

// A person's own workflow may not post a webhook's message under a name
// of its own: it posts as them, and would show them under any name.
func TestAPersonsWebhookPostsUnderNoNameOfItsOwn(t *testing.T) {
	w := newWorld(t)
	def := []byte(`{"trigger":{"kind":"webhook","overrides":true},"steps":[
	  {"id":"post","kind":"post","place":"` + w.channel.String() + `","message":"webhook"}]}`)
	got, err := w.s.Validate(w.as(w.owner), workflows.Request{Scope: workflows.ScopePerson, Name: "Hook", Definition: def})
	if err != nil || !slices.ContainsFunc(got.Problems, func(p workflows.Problem) bool { return p.Path == "/definition/trigger/overrides" }) {
		t.Errorf("a person's: %+v %v", got.Problems, err)
	}
	got, err = w.s.Validate(w.as(w.owner), workflows.Request{Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Hook", Definition: def})
	if err != nil || slices.ContainsFunc(got.Problems, func(p workflows.Problem) bool { return p.Path == "/definition/trigger/overrides" }) {
		t.Errorf("a channel's: %+v %v", got.Problems, err)
	}
}
