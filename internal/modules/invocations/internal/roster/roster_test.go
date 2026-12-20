// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package roster_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/roster"
)

var (
	ada, admin = uuid.NewV7(), uuid.NewV7()
	orgs       = module.HostedAgent{ID: uuid.NewV7(), DisplayName: "Research", Initials: "RE", Owner: invocations.Nobody}
	adas       = module.HostedAgent{ID: uuid.NewV7(), DisplayName: "Ada's helper", Owner: ada}
	bobs       = module.HostedAgent{ID: uuid.NewV7(), DisplayName: "bob's helper", Owner: uuid.NewV7()}
	adasNotes  = identity.User{ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: "Ada's notes", OwnerID: &ada}
	adasTool   = identity.User{ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: "Ada's tool", OwnerID: &ada}
	ciBot      = identity.User{ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: "CI"}
	nightly    = identity.User{ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: "Nightly"}
	bob        = identity.User{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: "Bob"}
)

// sources answer as the old operations do: listAssistants and
// getAssistant the organization's and one's own (every one for an admin),
// listMyServiceAccounts one's own (newest first, as no order the list
// keeps), listUsers and one account by id only for an admin, in
// identity's order by name, each by the scope its operation needs. asked
// records which sources ran.
type sources struct {
	off bool
	// flows: identity's list ends with a workflow's account, no agent.
	flows bool
	asked []string
}

func (s *sources) of() roster.Sources {
	return roster.Sources{
		Assistants: s, Own: s.own, Every: s.every, Account: s.account, Describe: describe,
	}
}

// Visible implements module.Agents: none while the module is off.
func (s *sources) Visible(ctx context.Context) ([]module.HostedAgent, error) {
	p, err := operation(ctx, identity.ScopeAssistantRead)
	if err != nil || s.off {
		return nil, err
	}
	s.asked = append(s.asked, "assistants")
	return slices.DeleteFunc([]module.HostedAgent{orgs, adas, bobs}, func(h module.HostedAgent) bool { return !sees(p, h) }), nil
}

// VisibleOne implements module.Agents.
func (s *sources) VisibleOne(ctx context.Context, id uuid.UUID) (module.HostedAgent, bool, error) {
	p, err := operation(ctx, identity.ScopeAssistantRead, identity.ScopeAssistantWrite)
	if err != nil || s.off {
		return module.HostedAgent{}, false, err
	}
	s.asked = append(s.asked, "assistant")
	for _, h := range []module.HostedAgent{orgs, adas, bobs} {
		if h.ID == id && sees(p, h) {
			return h, true, nil
		}
	}
	return module.HostedAgent{}, false, nil
}

func (s *sources) own(ctx context.Context) ([]identity.User, error) {
	p, err := operation(ctx, identity.ScopeIdentityRead, identity.ScopeIdentityWrite)
	if err != nil {
		return nil, err
	}
	s.asked = append(s.asked, "own")
	if p.UserID == ada {
		return []identity.User{adasTool, adasNotes}, nil
	}
	return nil, nil
}

func (s *sources) every(ctx context.Context, cursor string, limit int) ([]identity.User, string, error) {
	if err := anAdmin(ctx); err != nil {
		return nil, "", err
	}
	s.asked = append(s.asked, "every "+cursor)
	every := []identity.User{adasNotes, adasTool, ciBot}
	if s.flows {
		every = append(every, nightly)
	}
	from, _ := strconv.Atoi(cursor)
	to := min(from+limit, len(every))
	if to == len(every) {
		return every[from:to], "", nil
	}
	return every[from:to], strconv.Itoa(to), nil
}

func (s *sources) account(ctx context.Context, id uuid.UUID) (identity.User, error) {
	if err := anAdmin(ctx); err != nil {
		return identity.User{}, err
	}
	s.asked = append(s.asked, "account")
	for _, u := range []identity.User{adasNotes, adasTool, ciBot, bob, nightly} {
		if u.ID == id {
			return u, nil
		}
	}
	return identity.User{}, identity.ErrNotFound
}

// describe says Ada's tool is askable, the other service accounts are
// agents that are not, Nightly a workflow's account.
func describe(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Described, error) {
	out := map[uuid.UUID]identity.Described{}
	for _, id := range ids {
		out[id] = identity.Described{Party: identity.PartyAgent, Runtime: identity.RuntimeExternal, Askable: id == adasTool.ID}
	}
	if _, ok := out[nightly.ID]; ok {
		out[nightly.ID] = identity.Described{Party: identity.PartyWorkflow}
	}
	return out, nil
}

func sees(p identity.Principal, h module.HostedAgent) bool {
	return h.Owner == invocations.Nobody || h.Owner == p.UserID || p.ActsAsAdmin()
}

// anAdmin refuses all but an admin in identity's area, as listUsers.
func anAdmin(ctx context.Context) error {
	p, err := operation(ctx, identity.ScopeIdentityRead, identity.ScopeIdentityWrite)
	if err != nil {
		return err
	}
	if !p.ActsAsAdmin() {
		return identity.ErrForbidden
	}
	return nil
}

// operation is the caller, refused without one of scopes, as the old operation's
// scopes middleware would. Its admin rights are those of the area the
// caller acts in (identity.Principal.ForOperation).
func operation(ctx context.Context, scopes ...string) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, err
	}
	if !slices.ContainsFunc(scopes, p.Allows) {
		return p, errors.New("called without the scope of its operation")
	}
	return p, nil
}

// sealer seals by prefixing the binding, enough to tell a cursor of
// another caller.
type sealer struct{}

func (sealer) Seal(_ context.Context, plain []byte, binding ...string) ([]byte, error) {
	return append([]byte(strings.Join(binding, "|")+"\x00"), plain...), nil
}

func (sealer) Open(_ context.Context, sealed []byte, binding ...string) ([]byte, error) {
	plain, ok := bytes.CutPrefix(sealed, []byte(strings.Join(binding, "|")+"\x00"))
	if !ok {
		return nil, errors.New("sealed for another")
	}
	return plain, nil
}

func newRoster(src *sources) *roster.Service { return roster.New(src.of(), sealer{}) }

func as(id uuid.UUID, role identity.Role, scopes ...string) context.Context {
	p := identity.Principal{UserID: id, Role: role, Scopes: scopes}
	if scopes != nil {
		p.KeyID = uuid.NewV7()
	}
	return identity.WithPrincipal(context.Background(), p.ForOperation(identity.ScopeAgentRead))
}

func ids(agents []roster.Agent) []uuid.UUID {
	out := make([]uuid.UUID, len(agents))
	for i, a := range agents {
		out[i] = a.ID
	}
	return out
}

// pages reads every page of r's list at limit: each page's agents.
func pages(t *testing.T, r *roster.Service, ctx context.Context, limit int) [][]uuid.UUID {
	t.Helper()
	var out [][]uuid.UUID
	cursor := ""
	for range 10 {
		page, next, err := r.List(ctx, cursor, limit)
		if err != nil {
			t.Fatalf("page %d: %v", len(out), err)
		}
		out = append(out, ids(page))
		if next == "" {
			return out
		}
		cursor = next
	}
	t.Fatal("more than 10 pages")
	return nil
}

// every is the whole list, page by page.
func every(t *testing.T, r *roster.Service, ctx context.Context) []uuid.UUID {
	t.Helper()
	return slices.Concat(pages(t, r, ctx, 50)...)
}

func TestAMemberSeesWhatTheOldListsShowThem(t *testing.T) {
	src := &sources{}
	got := every(t, newRoster(src), as(ada, identity.RoleMember))
	if want := []uuid.UUID{adas.ID, orgs.ID, adasNotes.ID, adasTool.ID}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if !slices.Equal(src.asked, []string{"assistants", "own"}) {
		t.Errorf("asked %v", src.asked)
	}
}

func TestAnAdminSeesEveryAgentOfEveryPage(t *testing.T) {
	got := every(t, newRoster(&sources{}), as(admin, identity.RoleAdmin))
	// The assistants by name whatever its case, then identity's order.
	want := []uuid.UUID{adas.ID, bobs.ID, orgs.ID, adasNotes.ID, adasTool.ID, ciBot.ID}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// A page ends where its limit does, in either part, and the next goes on
// from there: across the assistants' end into the service accounts, an
// admin's through identity's pages, a member's through their own.
func TestPagesGoOnAcrossTheAssistantsAndTheServiceAccounts(t *testing.T) {
	for name, c := range map[string]struct {
		ctx   context.Context
		limit int
		want  [][]uuid.UUID
	}{
		"an admin by two": {as(admin, identity.RoleAdmin), 2, [][]uuid.UUID{
			{adas.ID, bobs.ID}, {orgs.ID, adasNotes.ID}, {adasTool.ID, ciBot.ID},
		}},
		"an admin by three": {as(admin, identity.RoleAdmin), 3, [][]uuid.UUID{
			{adas.ID, bobs.ID, orgs.ID}, {adasNotes.ID, adasTool.ID, ciBot.ID},
		}},
		"a member by one": {as(ada, identity.RoleMember), 1, [][]uuid.UUID{
			{adas.ID}, {orgs.ID}, {adasNotes.ID}, {adasTool.ID},
		}},
		"a member by three": {as(ada, identity.RoleMember), 3, [][]uuid.UUID{
			{adas.ID, orgs.ID, adasNotes.ID}, {adasTool.ID},
		}},
	} {
		got := pages(t, newRoster(&sources{}), c.ctx, c.limit)
		if !slices.EqualFunc(got, c.want, slices.Equal) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

// A cursor is opaque and opens only for whom it was given to.
func TestACursorOpensOnlyForItsCaller(t *testing.T) {
	r := newRoster(&sources{})
	_, next, err := r.List(as(ada, identity.RoleMember), "", 1)
	if err != nil || next == "" {
		t.Fatalf("first page: %q, %v", next, err)
	}
	if strings.Contains(next, adas.ID.String()) {
		t.Errorf("the cursor names the agent: %q", next)
	}
	for _, cursor := range []string{next, "!!", "bm90IG9uZQ"} {
		if _, _, err := r.List(as(admin, identity.RoleAdmin), cursor, 1); !errors.Is(err, invocations.ErrInvalidInput) {
			t.Errorf("%q for another: %v", cursor, err)
		}
	}
}

// A key sees an agent only where it could call the old operation: the
// assistants with assistant:read, the service accounts with
// identity:read, everyone's only with identity:admin-read.
func TestAKeySeesOnlyWhatItsScopesList(t *testing.T) {
	for name, c := range map[string]struct {
		ctx  context.Context
		want []uuid.UUID
	}{
		"agent:read alone":    {as(ada, identity.RoleMember, identity.ScopeAgentRead), nil},
		"with assistant:read": {as(ada, identity.RoleMember, identity.ScopeAgentRead, identity.ScopeAssistantRead), []uuid.UUID{adas.ID, orgs.ID}},
		"with identity:read": {
			as(ada, identity.RoleMember, identity.ScopeAgentRead, identity.ScopeIdentityRead), []uuid.UUID{adasNotes.ID, adasTool.ID},
		},
		// Admin rights in the agents' area are none in identity's.
		"an admin's without identity:admin-read": {
			as(admin, identity.RoleAdmin, identity.ScopeAgentRead, identity.ScopeAgentAdminRead, identity.ScopeIdentityRead), nil,
		},
		"an admin's with identity:admin-read": {
			as(admin, identity.RoleAdmin, identity.ScopeAgentRead, identity.ScopeIdentityRead, identity.ScopeIdentityAdminRead),
			[]uuid.UUID{adasNotes.ID, adasTool.ID, ciBot.ID},
		},
	} {
		if got := every(t, newRoster(&sources{}), c.ctx); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestEachRuntimeIsAddressedAndGrantedAsItIsAsked(t *testing.T) {
	got, _, err := newRoster(&sources{}).List(as(admin, identity.RoleAdmin), "", 50)
	if err != nil {
		t.Fatal(err)
	}
	thread, message := grants.Grant{Reach: grants.Thread}, grants.Grant{Reach: grants.Message}
	for _, a := range got {
		switch a.ID {
		case orgs.ID:
			if a.Runtime != identity.RuntimeHosted || a.Grant == nil || *a.Grant != thread || a.Initials != "RE" ||
				!slices.Equal(a.Addressing, []roster.Addressing{roster.Membership, roster.Direct, roster.Mention}) {
				t.Errorf("an assistant: %+v", a)
			}
		case adasTool.ID:
			if a.Runtime != identity.RuntimeExternal || !a.Askable || a.Grant == nil || *a.Grant != message || a.Owner != ada ||
				!slices.Equal(a.Addressing, []roster.Addressing{roster.Membership, roster.Mention}) {
				t.Errorf("an outside agent: %+v", a)
			}
		case ciBot.ID:
			if a.Runtime != identity.RuntimeExternal || a.Askable || a.Grant != nil || !slices.Equal(a.Addressing, []roster.Addressing{roster.Membership}) {
				t.Errorf("an external agent that is not askable: %+v", a)
			}
		}
	}
}

// An owner reads their own agents' log, an admin every agent's.
func TestTheLogIsVisibleToTheOwnerAndAdmins(t *testing.T) {
	got, _, err := newRoster(&sources{}).List(as(ada, identity.RoleMember), "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range got {
		if a.LogVisible != (a.Owner == ada) {
			t.Errorf("%s: log visible %v", a.DisplayName, a.LogVisible)
		}
	}
	all, _, err := newRoster(&sources{}).List(as(admin, identity.RoleAdmin), "", 50)
	if err != nil || slices.ContainsFunc(all, func(a roster.Agent) bool { return !a.LogVisible }) {
		t.Errorf("an admin: %+v, %v", all, err)
	}
}

func TestWithoutTheAssistantModuleOnlyServiceAccountsShow(t *testing.T) {
	got := every(t, newRoster(&sources{off: true}), as(ada, identity.RoleMember))
	if !slices.Equal(got, []uuid.UUID{adasNotes.ID, adasTool.ID}) {
		t.Errorf("got %v", got)
	}
	if _, err := newRoster(&sources{off: true}).Get(as(ada, identity.RoleMember), adas.ID); !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("an assistant while the module is off: %v", err)
	}
}

// One agent is looked up by id in its own source, never by reading the
// list, and only one the list shows the caller is found.
func TestOneAgentIsOneTheListShows(t *testing.T) {
	for name, c := range map[string]struct {
		ctx   context.Context
		id    uuid.UUID
		found bool
	}{
		"a member's own assistant":       {as(ada, identity.RoleMember), adas.ID, true},
		"a member's own service account": {as(ada, identity.RoleMember), adasTool.ID, true},
		"another's assistant":            {as(ada, identity.RoleMember), bobs.ID, false},
		"the organization's account":     {as(ada, identity.RoleMember), ciBot.ID, false},
		"a person":                       {as(admin, identity.RoleAdmin), bob.ID, false},
		"no account":                     {as(admin, identity.RoleAdmin), uuid.NewV7(), false},
		"an admin, any account":          {as(admin, identity.RoleAdmin), ciBot.ID, true},
		"an admin's key without identity:admin-read": {
			as(admin, identity.RoleAdmin, identity.ScopeAgentRead, identity.ScopeAgentAdminRead, identity.ScopeIdentityRead), ciBot.ID, false,
		},
	} {
		src := &sources{}
		got, err := newRoster(src).Get(c.ctx, c.id)
		switch {
		case c.found && (err != nil || got.ID != c.id):
			t.Errorf("%s: %+v, %v", name, got, err)
		case !c.found && !errors.Is(err, invocations.ErrNotFound):
			t.Errorf("%s: %+v, %v, want not found", name, got, err)
		}
		if slices.ContainsFunc(src.asked, func(s string) bool { return s == "assistants" || strings.HasPrefix(s, "every") }) {
			t.Errorf("%s: read a list: %v", name, src.asked)
		}
	}
	got, err := newRoster(&sources{}).Get(as(ada, identity.RoleMember), adasTool.ID)
	if err != nil || got.Runtime != identity.RuntimeExternal || !got.LogVisible {
		t.Errorf("as the list shows it: %+v, %v", got, err)
	}
}

// A workflow's account is no agent: the list leaves it out, and it is
// not found by id, an admin's either.
func TestAWorkflowsAccountIsNoAgent(t *testing.T) {
	got := every(t, newRoster(&sources{flows: true}), as(admin, identity.RoleAdmin))
	if slices.Contains(got, nightly.ID) || !slices.Contains(got, ciBot.ID) {
		t.Errorf("the list %v", got)
	}
	if _, err := newRoster(&sources{flows: true}).Get(as(admin, identity.RoleAdmin), nightly.ID); !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("by id: %v", err)
	}
}

// A change looks its agent up with the write scope of its runtime, as
// updateAssistant and disableMyServiceAccount did: a key needs no read
// scope beside it, and the read scope alone manages nothing.
func TestAChangeFindsItsAgentByTheWriteScope(t *testing.T) {
	for _, c := range []struct {
		scope string
		id    uuid.UUID
	}{{identity.ScopeAssistantWrite, adas.ID}, {identity.ScopeIdentityWrite, adasTool.ID}} {
		key := as(ada, identity.RoleMember, c.scope)
		got, err := newRoster(&sources{}).Managed(key, c.id)
		if err != nil || got.ID != c.id {
			t.Errorf("with %s: %+v, %v", c.scope, got, err)
		}
		_, err = newRoster(&sources{}).Get(key, c.id)
		if !errors.Is(err, invocations.ErrNotFound) {
			t.Errorf("read with %s alone: %v", c.scope, err)
		}
	}
	key := as(ada, identity.RoleMember, identity.ScopeAssistantRead, identity.ScopeIdentityRead)
	if _, err := newRoster(&sources{}).Managed(key, adasTool.ID); !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("a change with the read scopes: %v", err)
	}
}

// Whether an admin's key reads an agent's log follows the log's own area,
// agent, not the scope it listed the agents with.
func TestTheLogIsVisibleByTheLogsArea(t *testing.T) {
	for _, c := range []struct {
		scopes []string
		want   bool
	}{
		{[]string{identity.ScopeAssistantRead, identity.ScopeAssistantAdminRead}, false},
		{[]string{identity.ScopeAssistantRead, identity.ScopeAgentAdminRead}, true},
	} {
		p := identity.Principal{UserID: admin, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: c.scopes}
		ctx := identity.WithPrincipal(context.Background(), p.ForOperation(identity.ScopeAssistantRead))
		got, err := newRoster(&sources{}).Get(ctx, orgs.ID)
		if err != nil || got.LogVisible != c.want {
			t.Errorf("%v: %+v, %v", c.scopes, got, err)
		}
	}
}
