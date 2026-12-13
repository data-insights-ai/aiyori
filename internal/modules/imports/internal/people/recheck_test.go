// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/importstest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
)

// lookups is identity's accounts as Recheck asks for them.
type lookups struct {
	users map[uuid.UUID]identity.User
	asked int
}

func (l *lookups) ImportTargets(context.Context) ([]identity.User, error) { return nil, nil }

func (l *lookups) ImportTargetsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	l.asked++
	var out []identity.User
	for _, id := range ids {
		if u, ok := l.users[id]; ok {
			out = append(out, u)
		}
	}
	return out, nil
}

// recheckRun is a run whose ada is preselected for an enabled member and
// bob for a disabled one.
func recheckRun(t *testing.T) (*importstest.Store, *lookups, uuid.UUID) {
	t.Helper()
	store := importstest.NewStore()
	runID := uuid.NewV7()
	if err := store.InsertRun(t.Context(), imports.Run{ID: runID, State: imports.StateReady, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	accounts := &lookups{users: map[uuid.UUID]identity.User{}}
	for _, name := range []string{"ada", "bob"} {
		suggest(t, store, accounts, runID, name, name == "bob")
	}
	return store, accounts, runID
}

// suggest adds a person preselected for a new account, disabled or not.
func suggest(t *testing.T, store *importstest.Store, accounts *lookups, runID uuid.UUID, name string, disabled bool) {
	t.Helper()
	u := identity.User{ID: uuid.NewV7(), Role: identity.RoleMember, Disabled: disabled, Email: name + "@example.org"}
	accounts.users[u.ID] = u
	p := people.Person{Username: name, Suggested: true}
	p.Action, p.AccountID = imports.ActionAccount, u.ID
	if err := store.People().AddPeople(t.Context(), runID, []people.Person{p}); err != nil {
		t.Fatal(err)
	}
}

// Under the run's lock, the person preselected for a disabled account is
// skipped, with the account as a hint, and the enabled member's stays.
func TestTheRecheckSkipsADisabledSuggestion(t *testing.T) {
	store, accounts, runID := recheckRun(t)
	n, err := people.New(store.People(), accounts, nil).Recheck(t.Context(), runID)
	if err != nil || n != 1 || accounts.asked != 1 {
		t.Fatalf("withdrew %d after %d lookups: %v", n, accounts.asked, err)
	}
	got, err := store.People().PeopleNamed(t.Context(), runID, []string{"ada", "bob"})
	if err != nil {
		t.Fatal(err)
	}
	for name, action := range map[string]imports.Action{"ada": imports.ActionAccount, "bob": imports.ActionSkip} {
		if got[name].Action != action {
			t.Errorf("%s: %+v", name, got[name])
		}
	}
}
