// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package roster_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/roster"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

var (
	ada, admin = uuid.NewV7(), uuid.NewV7()
	orgs       = invocations.Hosted{ID: uuid.NewV7(), DisplayName: "Research", Initials: "RE", Owner: invocations.Nobody}
	adas       = invocations.Hosted{ID: uuid.NewV7(), DisplayName: "Ada's helper", Owner: ada}
	bobs       = invocations.Hosted{ID: uuid.NewV7(), DisplayName: "Bob's helper", Owner: uuid.NewV7()}
	adasTool   = identity.User{ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: "Ada's tool", OwnerID: &ada}
	ciBot      = identity.User{ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: "CI"}
)

// sources answer as the old operations do: listAssistants the
// organization's and one's own (every one for an admin),
// listMyServiceAccounts one's own, listUsers only for an admin, each by
// the scope its operation needs. asked records which sources ran.
type sources struct {
	off   bool
	asked []string
}

func (s *sources) of() roster.Sources {
	return roster.Sources{
		Assistants: func(ctx context.Context) ([]invocations.Hosted, bool, error) {
			p, err := operation(ctx, identity.ScopeAssistantRead)
			if err != nil || s.off {
				return nil, !s.off, err
			}
			s.asked = append(s.asked, "assistants")
			return slices.DeleteFunc([]invocations.Hosted{orgs, adas, bobs}, func(h invocations.Hosted) bool {
				return h.Owner != invocations.Nobody && h.Owner != p.UserID && !p.ActsAsAdmin()
			}), true, nil
		},
		Own: func(ctx context.Context) ([]identity.User, error) {
			p, err := operation(ctx, identity.ScopeIdentityRead)
			if err != nil {
				return nil, err
			}
			s.asked = append(s.asked, "own")
			if p.UserID == ada {
				return []identity.User{adasTool}, nil
			}
			return nil, nil
		},
		Every: func(ctx context.Context, cursor string) ([]identity.User, string, error) {
			p, err := operation(ctx, identity.ScopeIdentityRead)
			if err != nil {
				return nil, "", err
			}
			if !p.ActsAsAdmin() {
				return nil, "", identity.ErrForbidden
			}
			s.asked = append(s.asked, "every "+cursor)
			if cursor == "" {
				return []identity.User{ciBot}, "next", nil
			}
			return []identity.User{adasTool}, "", nil
		},
		Runtimes: func(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Runtime, error) {
			out := map[uuid.UUID]identity.Runtime{}
			for _, id := range ids {
				out[id] = identity.RuntimeNone
			}
			out[adasTool.ID] = identity.RuntimeExternal
			return out, nil
		},
	}
}

// operation is the caller, refused without scope, as the old operation's
// scopes middleware would. Its admin rights are those of the area the
// caller acts in (identity.Principal.ForOperation).
func operation(ctx context.Context, scope string) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, err
	}
	if !p.Allows(scope) {
		return p, errors.New("called without the scope of its operation")
	}
	return p, nil
}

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

func TestAMemberSeesWhatTheOldListsShowThem(t *testing.T) {
	src := &sources{}
	got, err := roster.New(src.of()).List(as(ada, identity.RoleMember))
	if err != nil || !slices.Equal(ids(got), []uuid.UUID{adas.ID, orgs.ID, adasTool.ID}) {
		t.Fatalf("got %v, %v", ids(got), err)
	}
	if !slices.Equal(src.asked, []string{"assistants", "own"}) {
		t.Errorf("asked %v", src.asked)
	}
}

func TestAnAdminSeesEveryAgentOfEveryPage(t *testing.T) {
	src := &sources{}
	got, err := roster.New(src.of()).List(as(admin, identity.RoleAdmin))
	want := []uuid.UUID{adas.ID, bobs.ID, orgs.ID, adasTool.ID, ciBot.ID}
	if err != nil || !slices.Equal(ids(got), want) {
		t.Fatalf("got %v, want %v, %v", ids(got), want, err)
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
		"with identity:read":  {as(ada, identity.RoleMember, identity.ScopeAgentRead, identity.ScopeIdentityRead), []uuid.UUID{adasTool.ID}},
		// Admin rights in the agents' area are none in identity's.
		"an admin's without identity:admin-read": {
			as(admin, identity.RoleAdmin, identity.ScopeAgentRead, identity.ScopeAgentAdminRead, identity.ScopeIdentityRead), nil,
		},
		"an admin's with identity:admin-read": {
			as(admin, identity.RoleAdmin, identity.ScopeAgentRead, identity.ScopeIdentityRead, identity.ScopeIdentityAdminRead),
			[]uuid.UUID{adasTool.ID, ciBot.ID},
		},
	} {
		got, err := roster.New((&sources{}).of()).List(c.ctx)
		if err != nil || !slices.Equal(ids(got), c.want) {
			t.Errorf("%s: got %v, want %v, %v", name, ids(got), c.want, err)
		}
	}
}

func TestEachRuntimeIsAddressedAndGrantedAsItIsAsked(t *testing.T) {
	got, err := roster.New((&sources{}).of()).List(as(admin, identity.RoleAdmin))
	if err != nil {
		t.Fatal(err)
	}
	thread, message := grants.Grant{Reach: grants.Thread}, grants.Grant{Reach: grants.Message}
	for _, a := range got {
		switch a.ID {
		case orgs.ID:
			if a.Runtime != runtime.Hosted || a.Kind != identity.KindAssistant || a.Grant == nil || *a.Grant != thread || a.Initials != "RE" ||
				!slices.Equal(a.Addressing, []roster.Addressing{roster.Membership, roster.Direct, roster.Mention}) {
				t.Errorf("an assistant: %+v", a)
			}
		case adasTool.ID:
			if a.Runtime != runtime.External || a.Grant == nil || *a.Grant != message || a.Owner != ada ||
				!slices.Equal(a.Addressing, []roster.Addressing{roster.Membership, roster.Mention}) {
				t.Errorf("an outside agent: %+v", a)
			}
		case ciBot.ID:
			if a.Runtime != runtime.None || a.Grant != nil || !slices.Equal(a.Addressing, []roster.Addressing{roster.Membership}) {
				t.Errorf("an agent of runtime none: %+v", a)
			}
		}
	}
}

// An owner reads their own agents' log, an admin every agent's.
func TestTheLogIsVisibleToTheOwnerAndAdmins(t *testing.T) {
	got, err := roster.New((&sources{}).of()).List(as(ada, identity.RoleMember))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range got {
		if a.LogVisible != (a.Owner == ada) {
			t.Errorf("%s: log visible %v", a.DisplayName, a.LogVisible)
		}
	}
	all, err := roster.New((&sources{}).of()).List(as(admin, identity.RoleAdmin))
	if err != nil || slices.ContainsFunc(all, func(a roster.Agent) bool { return !a.LogVisible }) {
		t.Errorf("an admin: %+v, %v", all, err)
	}
}

func TestWithoutTheAssistantModuleOnlyServiceAccountsShow(t *testing.T) {
	src := &sources{off: true}
	got, err := roster.New(src.of()).List(as(ada, identity.RoleMember))
	if err != nil || !slices.Equal(ids(got), []uuid.UUID{adasTool.ID}) {
		t.Errorf("got %v, %v", ids(got), err)
	}
}

func TestOneAgentIsOneTheListShows(t *testing.T) {
	r := roster.New((&sources{}).of())
	got, err := r.Get(as(ada, identity.RoleMember), adasTool.ID)
	if err != nil || got.ID != adasTool.ID {
		t.Errorf("own: %+v, %v", got, err)
	}
	_, err = r.Get(as(ada, identity.RoleMember), bobs.ID)
	if !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("another's assistant: %v", err)
	}
}
