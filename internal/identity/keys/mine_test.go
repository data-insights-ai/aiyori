// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package keys_test

import (
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

func TestAKeyCannotMintKeysOrManageSessions(t *testing.T) {
	h := identitytest.NewStack(t)
	mine := keys.New(h.Service, h.Store)
	bob := h.Member()
	issued, _ := mine.CreateMyAPIKey(h.As(bob.Token), identity.NewAPIKey{Name: "CI", Scopes: []string{identity.ScopeIdentityWrite}})
	ctx, _ := h.AsKey(issued.Token)
	if _, err := mine.CreateMyAPIKey(ctx, identity.NewAPIKey{
		Name: "more", Scopes: []string{identity.ScopeIdentityWrite},
	}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a key minting a key: %v, want ErrForbidden", err)
	}
	if err := mine.RevokeMyAPIKey(ctx, issued.Key.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a key revoking keys: %v, want ErrForbidden", err)
	}
}

func TestAKeyNeverMayMoreThanItsOwner(t *testing.T) {
	h := identitytest.NewStack(t)
	mine := keys.New(h.Service, h.Store)
	bob := h.Member()
	for _, scopes := range [][]string{{identity.ScopeIdentityAdminRead}, {identity.ScopeChatWrite}, {}, {identity.ScopeIdentityRead, identity.ScopeIdentityRead}} {
		if _, err := mine.CreateMyAPIKey(h.As(bob.Token), identity.NewAPIKey{Name: "k", Scopes: scopes}); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("scopes %v: %v, want ErrInvalidInput", scopes, err)
		}
	}
	admin := h.Admin()
	issued, err := mine.CreateMyAPIKey(h.As(admin.Token), identity.NewAPIKey{Name: "ops", Scopes: []string{identity.ScopeIdentityRead}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := h.AsKey(issued.Token)
	if _, err := h.People.Users(ctx, people.UserQuery{}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("an admin's key without the admin scope lists accounts: %v, want ErrForbidden", err)
	}
}

func TestAKeyLastsAtMostAYear(t *testing.T) {
	h := identitytest.NewStack(t)
	mine := keys.New(h.Service, h.Store)
	bob := h.Member()
	for _, at := range []time.Time{h.Now, h.Now.Add(366 * 24 * time.Hour)} {
		_, err := mine.CreateMyAPIKey(h.As(bob.Token), identity.NewAPIKey{Name: "a", Scopes: []string{identity.ScopeIdentityRead}, ExpiresAt: &at})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("expires %v: %v, want ErrInvalidInput", at, err)
		}
	}
}

// The SCIM scopes are a provisioning connection's own (docs/explanation/provisioning.md): nobody
// chooses them for another key, an admin neither.
func TestOnlyAConnectionsKeyCarriesTheProvisioningScopes(t *testing.T) {
	h := identitytest.NewStack(t)
	mine := keys.New(h.Service, h.Store)
	for _, who := range []identity.SignedIn{h.Member(), h.Admin()} {
		for _, scope := range []string{identity.ScopeScimRead, identity.ScopeScimWrite} {
			if _, err := mine.CreateMyAPIKey(h.As(who.Token), identity.NewAPIKey{Name: "k", Scopes: []string{scope}}); !errors.Is(err, identity.ErrInvalidInput) {
				t.Errorf("%s's key with %s: %v, want ErrInvalidInput", who.User.Role, scope, err)
			}
		}
	}
}
