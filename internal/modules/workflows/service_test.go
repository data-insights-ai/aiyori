// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/workspace"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// world is a channel with an owner and a member, another channel only the
// owner reads, an encrypted one, and an enabled assistant. The label
// customer is on all three channels, unused on none.
type world struct {
	s                         *workflows.Service
	store                     *workflowstest.Store
	chat                      chats
	accounts                  accounts
	audit                     *auditLog
	owner, member, admin, bot uuid.UUID
	coowner                   uuid.UUID
	channel, other, sealed    uuid.UUID
	customer, unused          uuid.UUID
	// account is the account a workspace workflow gets.
	account uuid.UUID
	// labeled is the labels on each channel, which a test changes.
	labeled map[uuid.UUID][]uuid.UUID
	// others are the other sources' command names, which a test changes.
	others *[]string
	// held are the legal holds in force, which a test changes.
	held *records.HeldScope
	// sets are the data sets the steps fill.
	sets *dataSets
}

// newWorld is a world whose service has the ports each of with changed.
func newWorld(t *testing.T, with ...func(world, *workflows.Ports)) world {
	t.Helper()
	w := world{
		store: &workflowstest.Store{}, audit: &auditLog{},
		owner: uuid.NewV7(), member: uuid.NewV7(), admin: uuid.NewV7(), bot: uuid.NewV7(), coowner: uuid.NewV7(),
		channel: uuid.NewV7(), other: uuid.NewV7(), sealed: uuid.NewV7(),
		customer: uuid.NewV7(), unused: uuid.NewV7(), account: uuid.NewV7(),
		held: &records.HeldScope{}, sets: &dataSets{},
	}
	c := chats{
		{w.channel, w.owner}: {Role: chat.RoleOwner}, {w.channel, w.member}: {Role: chat.RoleMember},
		{w.channel, w.admin}: {}, {w.channel, w.coowner}: {Role: chat.RoleOwner},
		{w.other, w.owner}: {Role: chat.RoleMember}, {w.other, w.admin}: {Role: chat.RoleMember},
		{w.sealed, w.owner}: {Role: chat.RoleOwner, Encrypted: true},
	}
	accounts := accounts{
		kinds: map[uuid.UUID]identity.Kind{
			w.owner: identity.KindPerson, w.coowner: identity.KindPerson, w.member: identity.KindPerson, w.bot: identity.KindAssistant,
		},
		active: []uuid.UUID{w.owner, w.member, w.bot, w.account},
		erased: map[uuid.UUID]bool{},
		made:   w.account,
	}
	w.chat, w.accounts = c, accounts
	w.labeled = map[uuid.UUID][]uuid.UUID{w.channel: {w.customer}, w.other: {w.customer}, w.sealed: {w.customer}}
	w.others = &[]string{"ask", "gif"}
	l := labelSet{chats: c, names: map[uuid.UUID]string{w.customer: "customer", w.unused: "unused"}, on: w.labeled}
	spaces := workspace.New(workspace.Ports{Store: w.store, Labels: l, Accounts: accounts})
	ports := workflows.Ports{
		Store: w.store, Chat: c, Workspaces: spaces, Accounts: accounts, Audit: w.audit, Cursors: cursors(t), DataSets: w.sets,
		// An assistant's /ask and /gif come before the workflows' commands.
		OtherCommands: func(context.Context) ([]string, error) { return *w.others, nil },
		Held:          func(context.Context) (records.HeldScope, error) { return *w.held, nil },
		Integrations:  &workflowstest.Integrations{},
	}
	for _, change := range with {
		change(w, &ports)
	}
	w.s = workflows.NewService(ports)
	return w
}

func (w world) as(id uuid.UUID) context.Context {
	p := identity.Principal{UserID: id, Role: identity.RoleMember}
	if id == w.admin {
		p.Role = identity.RoleAdmin
	}
	return identity.WithPrincipal(context.Background(), p)
}

func (w world) request(def string) workflows.Request {
	return workflows.Request{Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Welcome", Definition: []byte(def)}
}

func (w world) welcome() string {
	return `{"trigger":{"kind":"member"},"steps":[
	  {"id":"hi","kind":"agent","agentId":"` + w.bot.String() + `","instruction":"Welcome {{trigger.member}}.","thread":"none"},
	  {"id":"tell","kind":"post","place":"` + w.other.String() + `","text":"{{trigger.member}} joined."}]}`
}

func TestAChannelOwnerCreatesAWorkflowThatMembersRead(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	if created.Version != 1 || !created.Enabled || created.OwnerID != w.owner {
		t.Errorf("created: %+v", created)
	}
	list, err := w.s.List(w.as(w.member), w.channel)
	if err != nil || len(list) != 1 || list[0].Manageable {
		t.Errorf("a member's list: %+v %v", list, err)
	}
	if _, err := w.s.Create(w.as(w.member), w.request(w.welcome())); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a member created one: %v", err)
	}
	if got := w.store.Events(); len(got) != 1 || got[0].ChannelID != w.channel {
		t.Errorf("events: %+v", got)
	}
	if !slices.Contains(w.audit.actions(), audit.WorkflowCreated) {
		t.Errorf("audit: %v", w.audit.actions())
	}
}

func TestAWorkflowNamesOnlyPlacesAndAccountsItsOwnerMayUse(t *testing.T) {
	w := newWorld(t)
	cases := map[string]struct{ def, path string }{
		"a place the owner does not read": {strings.ReplaceAll(w.welcome(), w.other.String(), uuid.NewV7().String()), "/definition/steps/1/place"},
		"an encrypted place":              {strings.ReplaceAll(w.welcome(), w.other.String(), w.sealed.String()), "/definition/steps/1/place"},
		"a person as the assistant":       {strings.ReplaceAll(w.welcome(), w.bot.String(), w.member.String()), "/definition/steps/0/agentId"},
		"a definition of no kind":         {`{"trigger":{"kind":"rain"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`, "/definition/trigger/kind"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := w.s.Create(w.as(w.owner), w.request(c.def))
			var invalid *workflows.Invalid
			if !errors.As(err, &invalid) || !errors.Is(err, workflows.ErrInvalidInput) ||
				!slices.ContainsFunc(invalid.Problems, func(p workflows.Problem) bool { return p.Path == c.path }) {
				t.Errorf("got %v, want a problem at %s", err, c.path)
			}
		})
	}
}

func TestValidatingListsThePlacesAndWhoPays(t *testing.T) {
	w := newWorld(t)
	got, err := w.s.Validate(w.as(w.member), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Places, []uuid.UUID{w.channel, w.other}) {
		t.Errorf("places: %v", got.Places)
	}
	if len(got.Problems) != 1 || got.Problems[0].Path != "/definition/steps/1/place" { // the member reads no other channel
		t.Errorf("problems: %+v", got.Problems)
	}
	if len(got.Payers) != 1 || got.Payers[0].ChannelID != w.channel || got.Payers[0].Side != workflows.SideChannel {
		t.Errorf("payers: %+v", got.Payers)
	}
}

func TestAnUpdateIsANewVersionFromTheVersionRead(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	def := strings.ReplaceAll(w.welcome(), "joined.", "is new here.")
	next, err := w.s.Update(w.as(w.admin), created.ID, workflows.Change{Version: 1, Definition: []byte(def), Enabled: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	if next.Version != 2 || next.Enabled {
		t.Errorf("updated: %+v", next)
	}
	if _, err := w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: 1, Name: new("Hello")}); !errors.Is(err, workflows.ErrStale) {
		t.Errorf("a stale version: %v", err)
	}
	versions, _, err := w.s.Versions(w.as(w.member), created.ID, 0, 10)
	if err != nil || len(versions) != 2 || versions[0].CreatedBy != w.admin {
		t.Errorf("versions: %+v %v", versions, err)
	}
	if got := w.audit.actions(); !slices.Contains(got, audit.WorkflowChanged) || !slices.Contains(got, audit.WorkflowPaused) {
		t.Errorf("audit: %v", got)
	}
}

// A workflow acts by the autonomy of its channel until its managers make
// it propose; that keeps its owner and version, a member may not, and the
// audit names the change.
func TestManagersMakeAWorkflowPropose(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil || created.Autonomy != identity.AutonomyAct {
		t.Fatalf("created: %+v, %v", created, err)
	}
	next, err := w.s.Update(w.as(w.coowner), created.ID, workflows.Change{Version: 1, Autonomy: new(identity.AutonomyPropose)})
	if err != nil || next.Autonomy != identity.AutonomyPropose || next.Version != 1 || next.OwnerID != w.owner {
		t.Fatalf("propose: %+v, %v", next, err)
	}
	if got, _ := w.s.Get(w.as(w.member), created.ID); got.Autonomy != identity.AutonomyPropose {
		t.Errorf("read back: %+v", got)
	}
	if !slices.Contains(w.audit.actions(), audit.WorkflowChanged) {
		t.Errorf("audit: %v", w.audit.actions())
	}
	_, err = w.s.Update(w.as(w.member), created.ID, workflows.Change{Version: 1, Autonomy: new(identity.AutonomyAct)})
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	_, err = w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: 1, Autonomy: new(identity.Autonomy("maybe"))})
	var invalid *workflows.Invalid
	if !errors.As(err, &invalid) || invalid.Problems[0].Path != "/autonomy" {
		t.Errorf("an unknown choice: %v", err)
	}
}

func TestErasingTheOwnerPausesTheWorkflowUntilSomeoneResumesIt(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	data, err := w.s.PersonalData(context.Background(), w.owner)
	if err != nil || len(data.Workflows) != 1 {
		t.Fatalf("export: %+v %v", data, err)
	}
	w.accounts.erased[w.owner] = true // identity erases the account first
	if err := w.s.ErasePerson(context.Background(), w.owner); err != nil {
		t.Fatal(err)
	}
	paused, err := w.s.Get(w.as(w.admin), created.ID)
	if err != nil || paused.Enabled || paused.OwnerID != (uuid.UUID{}) {
		t.Fatalf("after the erasure: %+v %v", paused, err)
	}
	told := slices.ContainsFunc(w.store.Notices(), func(r notify.Request) bool {
		return r.Recipients[0].UserID == w.coowner && r.Subject.ID == created.ID
	})
	if !told {
		t.Errorf("the channel's other owner heard nothing: %+v", w.store.Notices())
	}
	// A notice stored after the deletion cleared theirs would stay for good.
	for _, r := range w.store.Notices() {
		if slices.ContainsFunc(r.Recipients, func(to notify.Recipient) bool { return to.UserID == w.owner }) {
			t.Errorf("the erased owner is told: %+v", r)
		}
	}
	resumed, err := w.s.Update(w.as(w.admin), created.ID, workflows.Change{Version: 1, Enabled: new(true)})
	if err != nil || resumed.OwnerID != w.admin {
		t.Errorf("resumed: %+v %v", resumed, err)
	}
}

func TestAKeyLimitedToChannelsSeesOnlyWorkflowsWithinThem(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	limited := identity.WithPrincipal(context.Background(), identity.Principal{
		UserID: w.owner, Role: identity.RoleMember, KeyID: uuid.NewV7(), Channels: []uuid.UUID{w.channel},
	})
	if _, err := w.s.Get(limited, created.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a workflow that posts elsewhere: %v", err)
	}
}

// chats answers Channel for the caller from a table of (channel, person).
type chats map[[2]uuid.UUID]chat.ChannelView

// MayCreatePolls lets everyone create polls, the workspace's default.
func (c chats) MayCreatePolls(context.Context) error { return nil }

// adminPolls is chats in a workspace where only admins create polls.
type adminPolls struct{ chats }

func (adminPolls) MayCreatePolls(ctx context.Context) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if !p.ActsAsAdmin() {
		return chat.ErrForbidden
	}
	return nil
}

// managedDocuments are documents only a channel's owners and admins
// create; the channels of opened have their channel document.
type managedDocuments struct {
	chats
	opened map[uuid.UUID]bool
}

func (d managedDocuments) MayCreate(ctx context.Context, channelID uuid.UUID) (bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return false, err
	}
	c, err := d.Channel(ctx, channelID)
	return c.Role == chat.RoleOwner || p.ActsAsAdmin(), err
}

func (d managedDocuments) ChannelDocument(_ context.Context, channelID uuid.UUID) (documents.Document, error) {
	if d.opened[channelID] {
		return documents.Document{ChannelID: channelID}, nil
	}
	return documents.Document{}, documents.ErrNotFound
}

// Where managers alone create documents, a step that creates one is a
// manager's of its place to add: also one that would open the channel's
// document, not one that changes it.
func TestAStepThatCreatesADocumentIsForWritersWhoMay(t *testing.T) {
	w := newWorld(t)
	docs := managedDocuments{w.chat, map[uuid.UUID]bool{}}
	s := workflows.NewService(workflows.Ports{
		Store: w.store, Chat: w.chat, Accounts: w.accounts, Audit: w.audit, Cursors: cursors(t), Documents: docs,
	})
	refused := func(by uuid.UUID, step string) bool {
		t.Helper()
		v, err := s.Validate(w.as(by), w.request(`{"trigger":{"kind":"member"},"steps":[{"id":"d","kind":"document","text":"x",`+step+`}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if len(v.Problems) == 0 {
			return false
		}
		if len(v.Problems) != 1 || v.Problems[0].Path != "/definition/steps/0/write" || v.Problems[0].Code != "documentsNotAllowed" {
			t.Fatalf("problems %+v", v.Problems)
		}
		return true
	}
	create, there := `"write":"create","title":"Notes"`, `,"place":"`+w.other.String()+`"`
	if refused(w.owner, create) {
		t.Error("refused to the channel's owner")
	}
	if !refused(w.owner, create+there) || !refused(w.owner, `"write":"append"`+there) {
		t.Error("allowed in a channel the writer does not manage")
	}
	if refused(w.admin, create+there) {
		t.Error("refused to an admin")
	}
	docs.opened[w.other] = true
	if refused(w.owner, `"write":"append"`+there) {
		t.Error("refused to change the channel's document")
	}
}

// Where only admins create polls, a poll step is its writer's to add as
// they may post polls (docs/explanation/workflows.md, "Identity"): a channel owner who is no
// admin gets a problem on the step, an admin writes it.
func TestAPollStepIsForWritersWhoMayCreatePolls(t *testing.T) {
	w := newWorld(t)
	s := workflows.NewService(workflows.Ports{Store: w.store, Chat: adminPolls{w.chat}, Accounts: w.accounts, Audit: w.audit, Cursors: cursors(t)})
	def := `{"trigger":{"kind":"member"},"steps":[{"id":"p","kind":"poll","question":"Lunch?","options":["Pizza","Sushi"]}]}`
	_, err := s.Create(w.as(w.owner), w.request(def))
	var invalid *workflows.Invalid
	refused := errors.As(err, &invalid) && slices.ContainsFunc(invalid.Problems, func(p workflows.Problem) bool {
		return p.Path == "/definition/steps/0/kind" && p.Code == "pollsNotAllowed"
	})
	if !refused {
		t.Errorf("a channel owner who is no admin: %v; want pollsNotAllowed on the step", err)
	}
	_, err = s.Create(w.as(w.admin), w.request(def))
	if err != nil {
		t.Errorf("an admin: %v", err)
	}
}

func (c chats) Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.ChannelView{}, err
	}
	v, ok := c[[2]uuid.UUID{id, p.UserID}]
	if !ok || !p.Reaches(id) {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	v.ID, v.Kind = id, chat.KindPrivate
	return v, nil
}

type accounts struct {
	kinds  map[uuid.UUID]identity.Kind
	active []uuid.UUID
	erased map[uuid.UUID]bool
	// made is the account CreateWorkflowAccount makes.
	made uuid.UUID
}

func (a accounts) CreateWorkflowAccount(context.Context, string) (identity.User, error) {
	return identity.User{ID: a.made, Kind: identity.KindService}, nil
}

func (a accounts) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	out := map[uuid.UUID]identity.Kind{}
	for _, id := range ids {
		if k, ok := a.kinds[id]; ok {
			out[id] = k
		}
	}
	return out, nil
}

func (a accounts) ActiveOf(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		if slices.Contains(a.active, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (a accounts) AccountsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	out := make([]identity.User, len(ids))
	for i, id := range ids {
		out[i] = identity.User{ID: id, Kind: identity.KindPerson, Email: "someone@example.org"}
		if a.erased[id] {
			out[i].Email = ""
		}
	}
	return out, nil
}

type auditLog struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (a *auditLog) Record(_ context.Context, e audit.Entry) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
}

func (a *auditLog) actions() []audit.Action {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []audit.Action
	for _, e := range a.entries {
		out = append(out, e.Action)
	}
	return out
}

// A second owner of the channel who writes a new version owns the
// workflow from then on, so it never acts with rights its writer lacks:
// the definition is checked as the writer, who does not read the other
// channel the first owner's version posts to.
func TestWhoWritesAVersionOrEnablesAWorkflowOwnsIt(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.s.Update(w.as(w.coowner), created.ID, workflows.Change{Version: 1, Definition: []byte(w.welcome())})
	if !errors.Is(err, workflows.ErrInvalidInput) {
		t.Fatalf("a version naming a place its writer does not read: %v", err)
	}
	renamed, err := w.s.Update(w.as(w.coowner), created.ID, workflows.Change{Version: 1, Name: new("Hello"), Enabled: new(false)})
	if err != nil || renamed.OwnerID != w.owner || renamed.Enabled {
		t.Fatalf("renaming and disabling keep the owner: %+v %v", renamed, err)
	}
	enabled, err := w.s.Update(w.as(w.coowner), created.ID, workflows.Change{Version: 1, Enabled: new(true)})
	if !errors.Is(err, workflows.ErrInvalidInput) {
		t.Fatalf("enabling takes the workflow over and is checked as the caller: %+v %v", enabled, err)
	}
	local := `{"trigger":{"kind":"member"},"steps":[{"id":"hi","kind":"post","text":"Welcome {{trigger.member}}."}]}`
	next, err := w.s.Update(w.as(w.coowner), created.ID, workflows.Change{Version: 1, Definition: []byte(local), Enabled: new(true)})
	if err != nil || next.OwnerID != w.coowner || next.Version != 2 {
		t.Errorf("a new version by the second owner: %+v %v", next, err)
	}
}

// A stored definition the catalog no longer reads in full may name places
// the check cannot list: a key limited to channels does not see it, while
// one within the channels of a readable definition does.
func TestAKeyLimitedToChannelsSeesNoWorkflowTheCatalogCannotRead(t *testing.T) {
	w := newWorld(t)
	within, err := w.s.Create(w.as(w.owner), w.request(`{"trigger":{"kind":"member"},"steps":[{"id":"hi","kind":"post","text":"Hi {{trigger.member}}."}]}`))
	if err != nil {
		t.Fatal(err)
	}
	unknown := workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: w.channel, OwnerID: w.owner, Name: "Later", Enabled: true, Version: 1,
		Definition: []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"x","kind":"call","endpoint":"` + w.other.String() + `"}]}`),
	}
	if err := w.store.Insert(context.Background(), unknown, workflows.DefaultLimits.WorkflowsPerChannel, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	limited := identity.WithPrincipal(context.Background(), identity.Principal{
		UserID: w.owner, Role: identity.RoleMember, KeyID: uuid.NewV7(), Channels: []uuid.UUID{w.channel},
	})
	_, err = w.s.Get(limited, unknown.ID)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a definition the catalog cannot read: %v", err)
	}
	listed, err := w.s.List(limited, w.channel)
	if err != nil || len(listed) != 1 || listed[0].ID != within.ID {
		t.Errorf("listed %+v, %v", listed, err)
	}
}

// Erasing an owner changes each of their workflows, the disabled ones
// too, which lose their owner: every one is told to the channel, the
// enabled one first as it pauses.
func TestErasingTheOwnerTellsEveryWorkflowThatLostThem(t *testing.T) {
	w := newWorld(t)
	on, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	r := w.request(w.welcome())
	r.Name, r.Enabled = "Off", new(false)
	off, err := w.s.Create(w.as(w.owner), r)
	if err != nil {
		t.Fatal(err)
	}
	before := len(w.store.Events())
	if err := w.s.ErasePerson(context.Background(), w.owner); err != nil {
		t.Fatal(err)
	}
	got := w.store.Events()[before:]
	want := []workflows.Event{{ChannelID: w.channel, WorkflowID: on.ID}, {ChannelID: w.channel, WorkflowID: on.ID}, {ChannelID: w.channel, WorkflowID: off.ID}}
	same := func(a, b workflows.Event) bool { return a.ChannelID == b.ChannelID && a.WorkflowID == b.WorkflowID }
	if !slices.EqualFunc(got, want, same) {
		t.Errorf("events %+v, want %+v", got, want)
	}
	if n := slices.Index(w.audit.actions(), audit.WorkflowPaused); n < 0 || slices.Index(w.audit.actions()[n+1:], audit.WorkflowPaused) >= 0 {
		t.Errorf("only the enabled one is audited as paused: %v", w.audit.actions())
	}
}

// validateWorkflow takes example values and lists them; a workflow that
// is stored acts, so createWorkflow refuses them at their paths.
func TestExampleValuesAreValidatedButNeverStored(t *testing.T) {
	w := newWorld(t)
	r := w.request(`{"trigger":{"kind":"member"},"steps":[{"id":"tell","kind":"post","place":{"example":"Team channel"},"text":"{{trigger.member}} joined."}]}`)
	v, err := w.s.Validate(w.as(w.owner), r)
	if err != nil || len(v.Problems) != 0 || len(v.Examples) != 1 || v.Examples[0].Path != "/definition/steps/0/place" || v.Examples[0].Type != "place" {
		t.Fatalf("validated %+v %v", v, err)
	}
	_, err = w.s.Create(w.as(w.owner), r)
	invalid, ok := errors.AsType[*workflows.Invalid](err)
	if !ok || len(invalid.Problems) != 1 || invalid.Problems[0].Path != "/definition/steps/0/place" {
		t.Errorf("create: %v", err)
	}
}

// A workflow's name is checked alone, as a template's workflow part needs.
func TestANameIsCheckedAlone(t *testing.T) {
	for name, want := range map[string]int{"Standup": 0, "  ": 1, strings.Repeat("a", workflows.MaxNameLen+1): 1} {
		problems := workflows.CheckName(name)
		if len(problems) != want || (want > 0 && (problems[0].Path != "/name" || problems[0].Code != "name")) {
			t.Errorf("%q: %+v", name, problems)
		}
	}
}

// A template's workflow part is checked before anyone applies it, so
// without a channel: against the catalog and the workspace's policy, its
// targets examples (docs/explanation/templates.md).
func TestADefinitionIsCheckedWithoutAChannel(t *testing.T) {
	w := newWorld(t)
	def := []byte(`{"trigger":{"kind":"member","place":{"example":"Team"}},"steps":[
	  {"id":"hi","kind":"agent","agentId":{"example":"Buddy"},"instruction":"Welcome {{trigger.member}}."}]}`)
	problems, err := w.s.CheckDefinition(context.Background(), def)
	if err != nil || len(problems) != 0 {
		t.Fatalf("checked %+v %v", problems, err)
	}
	problems, err = w.s.CheckDefinition(context.Background(), []byte(`{"trigger":{"kind":"member"},"steps":[]}`))
	if err != nil || len(problems) != 1 || problems[0].Path != "/definition/steps" || problems[0].Code != "steps" {
		t.Errorf("without steps: %+v %v", problems, err)
	}
	w.setPolicy(t, func(p *workflows.Policy) { p.StepKinds = []string{"post"} })
	problems, err = w.s.CheckDefinition(context.Background(), def)
	if err != nil || len(problems) != 1 || problems[0].Path != "/definition/steps/0/kind" || problems[0].Code != "stepNotAllowed" {
		t.Errorf("under the policy: %+v %v", problems, err)
	}
}

// A key limited to channels lists only the versions that stay within
// them: not an older one that named another channel, nor one the catalog
// no longer reads in full. Its cursor still reaches the older versions.
func TestAKeyLimitedToChannelsSeesOnlyVersionsWithinThem(t *testing.T) {
	w := newWorld(t)
	v1, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	within := `{"trigger":{"kind":"member"},"steps":[{"id":"tell","kind":"post","text":"{{trigger.member}} joined."}]}`
	versions := []string{`{"trigger":{"kind":"later"},"steps":[]}`, within, within}
	read := v1
	for i, def := range versions {
		next := read
		next.Version, next.Definition = i+2, []byte(def)
		if err := w.store.Update(context.Background(), next, read, true, w.owner, workflows.Event{}); err != nil {
			t.Fatal(err)
		}
		read = next
	}
	limited := identity.WithPrincipal(context.Background(), identity.Principal{
		UserID: w.owner, Role: identity.RoleMember, KeyID: uuid.NewV7(), Channels: []uuid.UUID{w.channel},
	})
	got, next, err := w.s.Versions(limited, v1.ID, 0, 3)
	if err != nil || len(got) != 2 || got[0].Number != 4 || got[1].Number != 3 || next != 2 {
		t.Fatalf("the first page: %+v next %d, %v; want 4 and 3, then from 2", got, next, err)
	}
	got, next, err = w.s.Versions(limited, v1.ID, next, 3)
	if err != nil || len(got) != 0 || next != 0 {
		t.Errorf("the older versions: %+v next %d, %v; want none, neither 2 (unreadable) nor 1 (another channel)", got, next, err)
	}
	all, _, err := w.s.Versions(w.as(w.owner), v1.ID, 0, 10)
	if err != nil || len(all) != 4 {
		t.Errorf("a session's versions: %d %v", len(all), err)
	}
}

// MayCreate answers whether the caller may create a workflow in the
// channel, as Create would, and stores nothing.
func TestMayCreateAnswersAsCreatingWouldWithoutStoring(t *testing.T) {
	w := newWorld(t)
	if name, err := w.s.MayCreate(w.as(w.owner), w.request(w.welcome())); err != nil || name != "Welcome" {
		t.Errorf("the owner: %q %v", name, err)
	}
	if _, err := w.s.MayCreate(w.as(w.member), w.request(w.welcome())); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	if list, err := w.s.List(w.as(w.owner), w.channel); err != nil || len(list) != 0 {
		t.Errorf("stored %+v %v", list, err)
	}
}

// last is the entry recorded last.
func (a *auditLog) last() audit.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.entries) == 0 {
		return audit.Entry{}
	}
	return a.entries[len(a.entries)-1]
}

// count is how many entries of action were recorded.
func (a *auditLog) count(action audit.Action) int {
	return len(slices.DeleteFunc(a.actions(), func(got audit.Action) bool { return got != action }))
}

// PrincipalOf is every account as a member: no test here asks for an
// admin's privilege.
func (a accounts) PrincipalOf(_ context.Context, userID, _ uuid.UUID) (identity.Principal, error) {
	return identity.Principal{UserID: userID, Role: identity.RoleMember}, nil
}

func (c chats) OwnerIDs(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for at, v := range c {
		if at[0] == channelID && v.Role == chat.RoleOwner {
			out = append(out, at[1])
		}
	}
	return out, nil
}

// A workflow is checked for a channel its writer is about to create: as
// its owner under the workspace's policy, with the channel an example.
func TestAWorkflowIsCheckedForAChannelThatDoesNotExistYet(t *testing.T) {
	w := newWorld(t)
	r := w.request(`{"trigger":{"kind":"member"},"steps":[{"id":"tell","kind":"post","place":{"example":"acme"},"text":"Hello."}]}`)
	r.ChannelID = uuid.UUID{}
	v, err := w.s.ValidateInNewChannel(w.as(w.member), r)
	if err != nil || len(v.Problems) != 0 {
		t.Errorf("a member: %+v, %v", v.Problems, err)
	}
	r.Definition = []byte(`{"trigger":{"kind":"member"},"steps":[]}`)
	v, err = w.s.ValidateInNewChannel(w.as(w.member), r)
	if err != nil || len(v.Problems) == 0 {
		t.Errorf("no steps: %+v, %v", v.Problems, err)
	}
	w.setPolicy(t, func(p *workflows.Policy) { p.Creators = workflows.CreatorsAdmins })
	_, err = w.s.ValidateInNewChannel(w.as(w.member), r)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("where only admins write workflows: %v", err)
	}
}

// A rename counts no version, so a change made on a workflow's name names
// it; and who may not see a person's own workflow learns only that it is
// there, from inside the server.
func TestAChangeMayNameTheNameItReplaces(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	was := created.Name
	renamed, err := w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: created.Version, Name: new("Ours")})
	if err != nil || renamed.Version != created.Version {
		t.Fatalf("renamed: %+v %v", renamed, err)
	}
	_, err = w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: created.Version, Named: &was, Name: new("Late")})
	if !errors.Is(err, workflows.ErrStale) {
		t.Errorf("on the name before: %v", err)
	}
	for id, want := range map[uuid.UUID]bool{created.ID: true, uuid.NewV7(): false} {
		there, err := w.s.Exists(t.Context(), id)
		if err != nil || there != want {
			t.Errorf("there %v, want %v: %v", there, want, err)
		}
	}
}
