// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
)

// Deleting one's own account needs a browser session signed in a moment
// ago; a key never may, an admin may delete a member's.
func TestWhoMayDeleteAnAccount(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	asBob := h.As(bob.Token)
	if err := h.records.CheckDeletion(asBob, bob.User.ID); err != nil {
		t.Errorf("a fresh session deleting its own account: %v", err)
	}
	if err := h.records.CheckDeletion(asBob, ada.User.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member deleting an admin: %v", err)
	}
	if err := h.records.CheckDeletion(h.As(ada.Token), bob.User.ID); err != nil {
		t.Errorf("an admin deleting a member: %v", err)
	}
	issued, err := keys.New(h.Service, h.Store).CreateMyAPIKey(asBob, identity.NewAPIKey{Name: "CI", Scopes: []string{identity.ScopeIdentityWrite}})
	if err != nil {
		t.Fatal(err)
	}
	asKey, err := h.AsKey(issued.Token)
	if err != nil {
		t.Fatal(err)
	}
	h.Advance(identity.FreshSession + time.Minute)
	if err := h.records.CheckDeletion(asBob, bob.User.ID); !errors.Is(err, identity.ErrSignInAgain) {
		t.Errorf("an old session deleting its own account: %v", err)
	}
	if err := h.records.CheckDeletion(asKey, bob.User.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a key deleting its account: %v", err)
	}
}

// An erased account keeps no address, name, access or settings, resolves
// to nothing, and its assistants become the organization's, disabled.
func TestErasingAnAccountLeavesNothingThatNamesIt(t *testing.T) {
	var ended []uuid.UUID
	h := newHarness(t, identity.WithAccessEnded(func(_ context.Context, id uuid.UUID) { ended = append(ended, id) }))
	ada := h.Admin()
	bob := h.Member()
	assistant, err := h.ServiceAccounts.CreateAssistantAccount(context.Background(), externalagents.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "Bob's helper", Initials: "BH", OwnerID: &bob.User.ID, CreatedBy: bob.User.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.records.EraseAccount(h.As(ada.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.records.AccountData(context.Background(), bob.User.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the erased account still resolves: %v", err)
	}
	if _, err := h.Service.Authenticate(context.Background(), bob.Token); err == nil {
		t.Error("the erased account's session still signs in")
	}
	data, err := h.records.AccountData(context.Background(), assistant.ID)
	if err != nil || data.User.OwnerID != nil || !data.User.Disabled {
		t.Errorf("the assistant afterwards: %+v, %v; want the organization's and disabled", data.User, err)
	}
	if len(ended) != 2 {
		t.Errorf("access ended for %v, want the account and its assistant", ended)
	}
	if err := h.records.EraseAccount(context.Background(), bob.User.ID); err != nil {
		t.Errorf("erasing again: %v, want nothing to do", err)
	}
}

// The last admin is not erased.
func TestTheLastAdminIsNotErased(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	if err := h.records.EraseAccount(h.As(ada.Token), ada.User.ID); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("erasing the last admin: %v", err)
	}
	grace := h.secondAdmin(h.As(ada.Token))
	if err := h.records.EraseAccount(h.As(ada.Token), ada.User.ID); err != nil {
		t.Errorf("erasing an admin while another remains: %v", err)
	}
	admins, err := h.Service.AdminIDs(context.Background())
	if err != nil || len(admins) != 1 || admins[0] != grace.User.ID {
		t.Errorf("admins afterwards: %v, %v", admins, err)
	}
}

// An erased account is no live account any more: it is not enabled,
// promoted or counted as an admin; and the keys of the assistants it
// owned end with it.
func TestAnErasedAccountCannotComeBack(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	asAda := h.As(ada.Token)
	grace := h.secondAdmin(asAda)
	helper, err := h.ServiceAccounts.CreateAssistantAccount(context.Background(), externalagents.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "Helper", Initials: "H", OwnerID: &grace.User.ID, CreatedBy: grace.User.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	key := identity.APIKey{
		ID: uuid.NewV7(), UserID: helper.ID, Name: "worker", SecretHash: make([]byte, 32), Scopes: []string{identity.ScopeChatRead},
		CreatedAt: h.Now, ExpiresAt: h.Now.Add(time.Hour),
	}
	if err := h.Store.InsertAPIKey(context.Background(), key); err != nil {
		t.Fatal(err)
	}
	if err := h.records.EraseAccount(asAda, grace.User.ID); err != nil {
		t.Fatal(err)
	}
	if keys, _ := h.Store.APIKeysOfUser(context.Background(), helper.ID, h.Now); len(keys) != 0 {
		t.Errorf("the released assistant still has keys: %+v", keys)
	}
	if _, err := h.Accounts.EnableUser(asAda, grace.User.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("enabling an erased account: %v", err)
	}
	if _, err := h.Accounts.SetRole(asAda, grace.User.ID, identity.RoleAdmin); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("promoting an erased account: %v", err)
	}
	if admins, _ := h.Service.AdminIDs(context.Background()); len(admins) != 1 {
		t.Errorf("admins %v, want only Ada", admins)
	}
	if removed, err := h.records.RemovedAccounts(asAda); err != nil || !slices.Equal(removed, []uuid.UUID{grace.User.ID}) {
		t.Errorf("removed accounts %v, %v; want the erased one, so clients name it", removed, err)
	}
}

// madeAdmin is a store on which a change commits between what an erasure
// reads and its transaction.
type madeAdmin struct {
	records.Store
	change func()
}

func (m madeAdmin) InTx(ctx context.Context, fn func(context.Context, identity.Store) error) error {
	m.change()
	return m.Store.InTx(ctx, fn)
}

// The workspace keeps an admin also when the account became the only one
// after the erasure read it.
func TestAnAccountMadeTheOnlyAdminMeanwhileIsNotErased(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	ada, bob := h.Admin(), h.Member()
	store := madeAdmin{Store: h.Store, change: func() {
		for id, role := range map[uuid.UUID]identity.Role{bob.User.ID: identity.RoleAdmin, ada.User.ID: identity.RoleMember} {
			if err := h.Store.SetUserRole(ctx, id, role); err != nil {
				t.Error(err)
			}
		}
	}}
	core, err := identity.NewService(store, h.Ceremonies, &identitytest.Authenticator{}, identitytest.Settings())
	if err != nil {
		t.Fatal(err)
	}
	err = records.New(core, store).EraseAccount(ctx, bob.User.ID)
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("erasing the only admin: %v, want ErrInvalidInput", err)
	}
	if u, err := h.Store.UserByID(ctx, bob.User.ID); err != nil || u.Disabled {
		t.Errorf("Bob %+v, %v; want him kept", u, err)
	}
}
