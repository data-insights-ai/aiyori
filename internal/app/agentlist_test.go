// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"encoding/json/v2"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// agentWorld is the key world with Bob's own service account and the
// organization's, and a key of Bob's with every scope.
type agentWorld struct {
	keyWorld
	bobsTool, orgBot uuid.UUID
	bobToken         string
}

func newAgentWorld(t *testing.T) agentWorld {
	t.Helper()
	w := agentWorld{keyWorld: newKeyWorld(t)}
	session := func(id uuid.UUID, role identity.Role) identity.Principal {
		return identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7(), SignedInAt: time.Now()}
	}
	ada, bob := identity.WithPrincipal(t.Context(), session(w.owner, identity.RoleAdmin)), identity.WithPrincipal(t.Context(), session(w.bob, identity.RoleMember))
	org, err := w.app.parts.ServiceAccounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "CI"})
	if err != nil {
		t.Fatal(err)
	}
	own, err := w.app.parts.ServiceAccounts.CreateServiceAccount(bob, serviceaccounts.NewServiceAccount{DisplayName: "Bob's tool"})
	if err != nil {
		t.Fatal(err)
	}
	issued, err := w.app.parts.Keys.CreateMyAPIKey(bob, identity.NewAPIKey{
		Name: "bob", Scopes: []string{identity.ScopeAgentRead, identity.ScopeAssistantRead, identity.ScopeIdentityRead},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.orgBot, w.bobsTool, w.bobToken = org.ID, own.ID, issued.Token
	return w
}

type agentPage struct {
	Items []struct {
		ID         uuid.UUID `json:"id"`
		Runtime    string    `json:"runtime"`
		LogVisible bool      `json:"logVisible"`
	} `json:"items"`
	NextCursor string `json:"nextCursor"`
}

// listed are the service accounts token's listAgents shows, page by page
// at limit; the assistants are the assistant module's, checked there.
func (w agentWorld) listed(t *testing.T, token, limit string) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	cursor := ""
	for range 20 {
		rec := w.callWith(t, token, http.MethodGet, "/agents?limit="+limit+"&cursor="+url.QueryEscape(cursor), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("listAgents %d: %s", rec.Code, rec.Body)
		}
		var page agentPage
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		for _, a := range page.Items {
			if a.Runtime == string(identity.RuntimeExternal) {
				out = append(out, a.ID)
			}
		}
		if page.NextCursor == "" {
			slices.SortFunc(out, uuid.UUID.Compare)
			return out
		}
		cursor = page.NextCursor
	}
	t.Fatal("more than 20 pages")
	return nil
}

func (w agentWorld) get(t *testing.T, token string, id uuid.UUID) int {
	t.Helper()
	return w.callWith(t, token, http.MethodGet, "/agents/"+id.String(), "").Code
}

func sorted(ids ...uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids
}

// listAgents and getAgent through identity's real services: a member sees
// their own service account, never the organization's; an admin's key
// sees everyone's only with identity:admin-read, whatever its agents'
// admin scope; a page of one goes on to the end.
func TestTheAgentListShowsWhatIdentityShowsTheCaller(t *testing.T) {
	t.Parallel()
	w := newAgentWorld(t)
	for _, limit := range []string{"1", "50"} {
		if got := w.listed(t, w.bobToken, limit); !slices.Equal(got, []uuid.UUID{w.bobsTool}) {
			t.Errorf("Bob by %s: %v", limit, got)
		}
	}
	if code := w.get(t, w.bobToken, w.bobsTool); code != http.StatusOK {
		t.Errorf("Bob's own: %d", code)
	}
	if code := w.get(t, w.bobToken, w.orgBot); code != http.StatusNotFound {
		t.Errorf("the organization's for Bob: %d", code)
	}
	if code := w.get(t, w.bobToken, w.bob); code != http.StatusNotFound {
		t.Errorf("a person: %d", code)
	}
	keys := map[string]string{}
	partial := w.adminKey(t, keys, []string{identity.ScopeAgentRead, identity.ScopeAgentAdminRead, identity.ScopeIdentityRead})
	if got := w.listed(t, partial, "50"); len(got) != 0 {
		t.Errorf("an admin's key without identity:admin-read: %v", got)
	}
	if code := w.get(t, partial, w.orgBot); code != http.StatusNotFound {
		t.Errorf("the organization's for that key: %d", code)
	}
	full := w.adminKey(t, keys, []string{identity.ScopeAgentRead, identity.ScopeIdentityRead, identity.ScopeIdentityAdminRead})
	for _, limit := range []string{"1", "50"} {
		if got, want := w.listed(t, full, limit), sorted(w.bobsTool, w.orgBot); !slices.Equal(got, want) {
			t.Errorf("an admin's key by %s: %v, want %v", limit, got, want)
		}
	}
	if code := w.get(t, full, w.orgBot); code != http.StatusOK {
		t.Errorf("the organization's for an admin: %d", code)
	}
}
