// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	peoplestep "github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
)

// peopleLines is an export whose people all write in town-square: Grace
// and Ada under addresses no account has, a newcomer, one to skip and one
// whose address no account can have.
var peopleLines = []string{
	`{"type":"version","version":1}`,
	`{"type":"team","team":{"name":"acme","display_name":"Acme","type":"O"}}`,
	`{"type":"channel","channel":{"team":"acme","name":"town-square","display_name":"Town Square","type":"O"}}`,
	`{"type":"user","user":{"username":"ghopper","email":"g.hopper@old.example.org","first_name":"Grace","last_name":"Hopper",` +
		`"teams":[{"name":"acme","channels":[{"name":"town-square","roles":"channel_user"}]}]}}`,
	`{"type":"user","user":{"username":"aking","email":"ada@old.example.org","first_name":"A.","last_name":"King","teams":[{"name":"acme",` +
		`"channels":[{"name":"town-square","roles":"channel_user"}]}]}}`,
	`{"type":"user","user":{"username":"newbie","email":"newbie@example.org","teams":[{"name":"acme","channels":[{"name":"town-square",` +
		`"roles":"channel_user"}]}]}}`,
	`{"type":"user","user":{"username":"intern","email":"intern@example.org","teams":[{"name":"acme","channels":[{"name":"town-square",` +
		`"roles":"channel_user"}]}]}}`,
	`{"type":"user","user":{"username":"ghost","email":"not an address","teams":[{"name":"acme","channels":[{"name":"town-square","roles":"channel_user"}]}]}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"ghopper","message":"Grace","create_at":1700000000000}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"aking","message":"Ada","create_at":1700000001000}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"newbie","message":"Newbie","create_at":1700000002000}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"intern","message":"Intern","create_at":1700000003000}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"ghost","message":"Ghost","create_at":1700000004000}}`,
}

func peopleZip(t *testing.T) []byte {
	return zipOf(t, [2]string{"export.jsonl", strings.Join(peopleLines, "\n") + "\n"})
}

// account adds an account of a person the import may map people to.
func (h *harness) account(email, name string) uuid.UUID {
	id := uuid.NewV7()
	h.people.byEmail[email], h.people.names[id], h.people.accounts[id] = id, name, true
	return id
}

// people lists a run's people of acme by username.
func (h *harness) peopleOf(runID uuid.UUID) map[string]peoplestep.Person {
	h.t.Helper()
	page, err := h.mapping.People(h.admin, runID, "acme", "", 0)
	if err != nil {
		h.t.Fatal(err)
	}
	out := map[string]peoplestep.Person{}
	for _, p := range page.Items {
		out[p.Username] = p
	}
	return out
}

func choice(a imports.Action, id uuid.UUID) imports.Choice {
	return imports.Choice{Action: a, AccountID: id}
}

// A person under another address lands on the account an admin maps them
// to, which their name only hinted at; a new account and a skip do what
// they say, and a run again keeps where each went.
func TestThePeopleGoWhereTheAdminMapsThem(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	grace, ada := h.account("grace@example.org", "Grace Hopper"), h.account("ada@example.org", "Ada Lovelace")
	read := h.upload(peopleZip(t))
	suggested := h.peopleOf(read.ID)
	want := map[string]imports.Choice{
		"ghopper": choice(imports.ActionNew, uuid.UUID{}), "aking": choice(imports.ActionNew, uuid.UUID{}), "newbie": choice(imports.ActionNew, uuid.UUID{}),
		"intern": choice(imports.ActionNew, uuid.UUID{}), "ghost": choice(imports.ActionSkip, uuid.UUID{}),
	}
	for name, c := range want {
		if p := suggested[name]; p.Choice != c || !p.Suggested || p.Kept {
			t.Errorf("%s suggested %+v, want %+v", name, p, c)
		}
	}
	if m := suggested["ghopper"].Match; m == nil || m.AccountID != grace || m.By != peoplestep.MatchName || m.AccountName != "Grace Hopper" {
		t.Errorf("the hint: %+v", m)
	}
	if suggested["aking"].Match != nil {
		t.Errorf("a hint without a match: %+v", suggested["aking"].Match)
	}
	err := h.mapping.Map(h.admin, read.ID, []peoplestep.Mapping{
		{Username: "ghopper", Choice: choice(imports.ActionAccount, grace)}, {Username: "aking", Choice: choice(imports.ActionAccount, ada)},
		{Username: "intern", Choice: choice(imports.ActionSkip, uuid.UUID{})},
	})
	if err != nil {
		t.Fatal(err)
	}
	checkMappingAudit(t, h, read.ID, grace, ada)
	if _, err := h.service.Start(h.admin, read.ID, "acme", nil); err != nil {
		t.Fatal(err)
	}
	h.work()
	done, _ := h.service.Run(h.admin, read.ID)
	if c := done.Counts; done.State != imports.StateDone || c.People != 1 || c.Matched != 2 || c.Removed != 2 || c.Messages != 5 {
		t.Fatalf("the run: %s %+v", done.State, c)
	}
	newbie := h.people.byEmail["newbie@example.org"]
	authors := checkAuthors(t, h, grace)
	if authors["Grace"] != grace || authors["Ada"] != ada || authors["Newbie"] != newbie ||
		!h.people.removed[authors["Intern"]] || !h.people.removed[authors["Ghost"]] {
		t.Errorf("authors %v", authors)
	}
	checkRunAgain(t, h, grace, ada, newbie)
}

// checkAuthors lists town-square's messages as grace reads them, each
// text with its author, and checks who of them is a member.
func checkAuthors(t *testing.T, h *harness, grace uuid.UUID) map[string]uuid.UUID {
	t.Helper()
	channels, err := h.parts.MyChannels(h.as(grace), uuid.UUID{}, 50, nil)
	if err != nil || len(channels.Items) != 1 {
		t.Fatalf("grace's channels %+v, %v", channels, err)
	}
	town := channels.Items[0]
	page, err := h.parts.Messages(h.as(grace), town.ID, uuid.UUID{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]uuid.UUID{}
	for _, m := range page.Items {
		out[m.Markdown] = m.AuthorID
	}
	members, err := h.chats.Members(h.as(grace), town.ID)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(members, func(m chat.Member) bool { return h.people.removed[m.UserID] }) || len(members) != 3 {
		t.Errorf("members %+v", members)
	}
	return out
}

// checkRunAgain runs the export again: everyone is kept where they went,
// which no admin can change, and nothing is made twice.
func checkRunAgain(t *testing.T, h *harness, grace, ada, newbie uuid.UUID) {
	t.Helper()
	read := h.upload(peopleZip(t))
	again := h.peopleOf(read.ID)
	want := map[string]imports.Choice{
		"ghopper": choice(imports.ActionAccount, grace), "aking": choice(imports.ActionAccount, ada), "newbie": choice(imports.ActionAccount, newbie),
		"intern": choice(imports.ActionSkip, uuid.UUID{}), "ghost": choice(imports.ActionSkip, uuid.UUID{}),
	}
	for name, c := range want {
		if p := again[name]; p.Choice != c || !p.Kept {
			t.Errorf("%s again %+v, want %+v", name, p, c)
		}
	}
	err := h.mapping.Map(h.admin, read.ID, []peoplestep.Mapping{{Username: "intern", Choice: choice(imports.ActionNew, uuid.UUID{})}})
	if !errors.Is(err, imports.ErrConflict) {
		t.Errorf("a kept person remapped: %v", err)
	}
	if _, err := h.service.Start(h.admin, read.ID, "acme", nil); err != nil {
		t.Fatal(err)
	}
	h.work()
	done, _ := h.service.Run(h.admin, read.ID)
	if done.State != imports.StateDone || done.Counts != (imports.Counts{}) {
		t.Errorf("the run again: %s %+v", done.State, done.Counts)
	}
	err = h.mapping.Map(h.admin, read.ID, []peoplestep.Mapping{{Username: "ghopper", Choice: choice(imports.ActionAccount, grace)}})
	if !errors.Is(err, imports.ErrConflict) {
		t.Errorf("mapped after the run: %v", err)
	}
}

// A new account needs an address no account has, an account a person's
// who may be mapped to, and a member maps nobody.
func TestAMappingIsChecked(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	h.account("newbie@example.org", "Someone")
	read := h.upload(peopleZip(t))
	for _, m := range []peoplestep.Mapping{
		{Username: "newbie", Choice: choice(imports.ActionNew, uuid.UUID{})},
		{Username: "ghost", Choice: choice(imports.ActionNew, uuid.UUID{})},
		{Username: "aking", Choice: choice(imports.ActionAccount, uuid.NewV7())},
		{Username: "aking", Choice: choice(imports.ActionSkip, h.people.admin)},
		{Username: "nobody", Choice: choice(imports.ActionSkip, uuid.UUID{})},
		{Username: "aking", Choice: choice("merge", uuid.UUID{})},
	} {
		if err := h.mapping.Map(h.admin, read.ID, []peoplestep.Mapping{m}); !errors.Is(err, imports.ErrInvalidInput) {
			t.Errorf("%+v: %v", m, err)
		}
	}
	err := h.mapping.Map(h.as(uuid.NewV7()), read.ID, []peoplestep.Mapping{{Username: "aking", Choice: choice(imports.ActionSkip, uuid.UUID{})}})
	if !errors.Is(err, imports.ErrForbidden) {
		t.Errorf("a member mapped: %v", err)
	}
	if err := h.mapping.Map(h.admin, read.ID, nil); !errors.Is(err, imports.ErrInvalidInput) {
		t.Errorf("an empty mapping: %v", err)
	}
}

// checkMappingAudit checks the entries of one mapping: how many people,
// and each sent to an existing account with the import's and the
// account's ids.
func checkMappingAudit(t *testing.T, h *harness, runID uuid.UUID, accounts ...uuid.UUID) {
	t.Helper()
	entries := slices.DeleteFunc(h.audit.Entries(), func(e audit.Entry) bool { return e.Action == audit.ImportCreated })
	if len(entries) != 1+len(accounts) || entries[0].Action != audit.ImportPeopleMapped || entries[0].Details["people"] != "3" {
		t.Fatalf("audit %+v", entries)
	}
	for i, id := range accounts {
		e := entries[1+i]
		if e.Action != audit.ImportPersonMapped || e.Target != "users/"+id.String() || e.Details["importId"] != runID.String() || e.Actor != h.people.admin {
			t.Errorf("the mapping onto %s: %+v", id, e)
		}
	}
}

// An admin's account is only a hint, even by address, until an admin
// maps the person onto it row by row; and a new account whose address an
// account took since never lands on that account.
func TestAnAdminsAccountAndATakenAddressNeedAnAdminsChoice(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	lines := append(slices.Clone(peopleLines[:3]),
		`{"type":"user","user":{"username":"boss","email":"ADMIN@example.org","teams":[{"name":"acme","channels":[{"name":"town-square","roles":"channel_user"}]}]}}`,
		peopleLines[5],
		`{"type":"post","post":{"team":"acme","channel":"town-square","user":"boss","message":"Boss","create_at":1700000000000}}`,
		peopleLines[10])
	read := h.upload(zipOf(t, [2]string{"export.jsonl", strings.Join(lines, "\n") + "\n"}))
	boss := h.peopleOf(read.ID)["boss"]
	if boss.Action != imports.ActionSkip || boss.Match == nil || boss.Match.AccountID != h.people.admin || boss.Match.By != peoplestep.MatchAddress {
		t.Fatalf("the admin's address preselected: %+v %+v", boss, boss.Match)
	}
	if err := h.mapping.Map(h.admin, read.ID, []peoplestep.Mapping{{Username: "boss", Choice: choice(imports.ActionAccount, h.people.admin)}}); err != nil {
		t.Fatal(err)
	}
	taken := h.account("newbie@example.org", "Someone Else")
	if _, err := h.service.Start(h.admin, read.ID, "acme", nil); err != nil {
		t.Fatal(err)
	}
	h.work()
	done, _ := h.service.Run(h.admin, read.ID)
	if c := done.Counts; c.Matched != 1 || c.Removed != 1 || c.People != 0 {
		t.Errorf("the run: %+v", c)
	}
	page, err := h.parts.Messages(h.admin, h.townSquare(h.people.admin), uuid.UUID{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range page.Items {
		if m.Markdown == "Boss" && m.AuthorID != h.people.admin || m.Markdown == "Newbie" && (m.AuthorID == taken || !h.people.removed[m.AuthorID]) {
			t.Errorf("%q by %s", m.Markdown, m.AuthorID)
		}
	}
}

// townSquare is the imported channel's id, as a member sees it.
func (h *harness) townSquare(member uuid.UUID) uuid.UUID {
	h.t.Helper()
	channels, err := h.parts.MyChannels(h.as(member), uuid.UUID{}, 50, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, c := range channels.Items {
		if c.Name == "town-square" {
			return c.ID
		}
	}
	h.t.Fatal("no town-square")
	return uuid.UUID{}
}

// A suggestion whose account is no longer an enabled member's when the
// run starts is skipped, with the account as a hint while people may go
// to it, and the run waits for an admin; an admin's choice stays.
func TestASuggestionWhoseAccountChangedWaitsForAnAdmin(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	newbie := h.account("newbie@example.org", "Newbie")
	grace := h.account("g.hopper@old.example.org", "Grace")
	intern := h.account("intern@example.org", "Intern")
	read := h.upload(peopleZip(t))
	if err := h.mapping.Map(h.admin, read.ID, []peoplestep.Mapping{{Username: "intern", Choice: choice(imports.ActionAccount, intern)}}); err != nil {
		t.Fatal(err)
	}
	h.people.roles[newbie], h.people.roles[grace], h.people.disabled[intern] = identity.RoleAdmin, "guest", true
	if _, err := h.service.Start(h.admin, read.ID, "acme", nil); !errors.Is(err, imports.ErrConflict) {
		t.Fatalf("started with changed suggestions: %v", err)
	}
	people := h.peopleOf(read.ID)
	if p := people["newbie"]; p.Action != imports.ActionSkip || p.Match == nil || p.Match.AccountID != newbie || p.Match.By != peoplestep.MatchAddress {
		t.Errorf("newbie, now an admin's: %+v %+v", p, p.Match)
	}
	if p := people["ghopper"]; p.Action != imports.ActionSkip || p.Match != nil {
		t.Errorf("Grace, now a guest: %+v %+v", p, p.Match)
	}
	if p := people["intern"]; p.Choice != choice(imports.ActionAccount, intern) {
		t.Errorf("the admin's choice changed: %+v", p)
	}
	if _, err := h.service.Start(h.admin, read.ID, "acme", nil); err != nil {
		t.Fatal(err)
	}
	h.work()
	done, _ := h.service.Run(h.admin, read.ID)
	if c := done.Counts; done.State != imports.StateDone || c.Matched != 1 || c.Removed != 3 || c.People != 1 {
		t.Errorf("the run: %s %+v", done.State, c)
	}
}

// An account a person was preselected for that becomes an admin's while
// the run imports stops it, ready for an admin, and a start goes on where
// it stopped; the people it imported keep where they went.
func TestAnAccountThatChangesDuringTheRunStopsIt(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	newbie := h.account("newbie@example.org", "Newbie")
	read := h.upload(peopleZip(t))
	if _, err := h.service.Start(h.admin, read.ID, "acme", nil); err != nil {
		t.Fatal(err)
	}
	h.people.roles[newbie] = identity.RoleAdmin
	h.work()
	stopped, _ := h.service.Run(h.admin, read.ID)
	if stopped.State != imports.StateReady || stopped.Failure != imports.FailurePeopleChanged || stopped.Team != "acme" {
		t.Fatalf("the run went on: %s %s %q", stopped.State, stopped.Failure, stopped.Team)
	}
	people := h.peopleOf(read.ID)
	if p := people["newbie"]; p.Action != imports.ActionSkip || p.Match == nil || p.Match.AccountID != newbie {
		t.Errorf("newbie: %+v %+v", p, p.Match)
	}
	if !people["ghopper"].Kept {
		t.Errorf("Grace, imported already, is not kept: %+v", people["ghopper"])
	}
	if err := h.mapping.Map(h.admin, read.ID, []peoplestep.Mapping{{Username: "ghopper", Action: imports.ActionSkip}}); !errors.Is(err, imports.ErrConflict) {
		t.Errorf("an imported person mapped again: %v", err)
	}
	if err := h.mapping.Map(h.admin, read.ID, []peoplestep.Mapping{{Username: "newbie", Choice: choice(imports.ActionAccount, newbie)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Start(h.admin, read.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	h.work()
	done, _ := h.service.Run(h.admin, read.ID)
	if done.State != imports.StateDone || done.Counts.People != 3 || done.Counts.Matched != 1 {
		t.Fatalf("the run: %s %+v", done.State, done.Counts)
	}
	page, err := h.parts.Messages(h.as(newbie), h.townSquare(newbie), uuid.UUID{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 5 || !slices.ContainsFunc(page.Items, func(m chat.MessageView) bool { return m.Markdown == "Newbie" && m.AuthorID == newbie }) {
		t.Errorf("messages %+v", page.Items)
	}
}

// An account an admin chose that no person may go to any more when the
// run imports them leaves them skipped, with a problem.
func TestAChosenAccountThatIsGoneIsSkipped(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	newbie := h.account("newbie@example.org", "Newbie")
	intern := h.account("intern@example.org", "Intern")
	read := h.upload(peopleZip(t))
	if err := h.mapping.Map(h.admin, read.ID, []peoplestep.Mapping{{Username: "intern", Choice: choice(imports.ActionAccount, intern)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Start(h.admin, read.ID, "acme", nil); err != nil {
		t.Fatal(err)
	}
	h.people.roles[intern] = "guest"
	h.work()
	done, _ := h.service.Run(h.admin, read.ID)
	invalidLine7 := func(p imports.Problem) bool { return p.Reason == imports.SkipInvalid && p.Line == 7 }
	if done.State != imports.StateDone || done.Counts.Matched != 1 || done.Counts.Removed != 2 || !slices.ContainsFunc(done.Problems, invalidLine7) {
		t.Errorf("the run: %s %+v %+v", done.State, done.Counts, done.Problems)
	}
	page, err := h.parts.Messages(h.as(newbie), h.townSquare(newbie), uuid.UUID{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range page.Items {
		if m.Markdown == "Intern" && (m.AuthorID == intern || !h.people.removed[m.AuthorID]) {
			t.Errorf("%q by %s", m.Markdown, m.AuthorID)
		}
	}
}

// A step that dies after it recorded a person but before it kept them is
// tried again, which keeps them, so a run that stops later lets no admin
// map them again.
func TestARetryKeepsAPersonItRecorded(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	newbie := h.account("newbie@example.org", "Newbie")
	read := h.upload(peopleZip(t))
	if _, err := h.service.Start(h.admin, read.ID, "acme", nil); err != nil {
		t.Fatal(err)
	}
	h.store.TakeQueued()
	h.dies = errors.New("the step died")
	if err := h.steps.Step(t.Context(), read.ID); !errors.Is(err, h.dies) {
		t.Fatalf("the step: %v", err)
	}
	if h.peopleOf(read.ID)["ghopper"].Kept {
		t.Fatal("kept before the step died")
	}
	h.dies, h.people.roles[newbie] = nil, identity.RoleAdmin
	if err := h.steps.Step(t.Context(), read.ID); err != nil {
		t.Fatal(err)
	}
	h.work()
	stopped, _ := h.service.Run(h.admin, read.ID)
	if stopped.State != imports.StateReady || !h.peopleOf(read.ID)["ghopper"].Kept {
		t.Fatalf("the retry: %s %+v", stopped.State, h.peopleOf(read.ID)["ghopper"])
	}
	if err := h.mapping.Map(h.admin, read.ID, []peoplestep.Mapping{{Username: "ghopper", Action: imports.ActionSkip}}); !errors.Is(err, imports.ErrConflict) {
		t.Errorf("an imported person mapped again: %v", err)
	}
}
