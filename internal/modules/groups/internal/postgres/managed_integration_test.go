// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Two PATCHes of a managed group at once: the second waits from its read
// on until the first wrote, so both members are in. The race is forced:
// the second starts while the first works out its change; were the group
// read without its lock, AwaitLockWait would fail.
func TestTwoChangesOfAManagedGroupAtOnceBothHold(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	provider, ada, bob := signOnProvider(t, pool), account(t, pool), account(t, pool)
	conn := identity.ProvisioningAccount{AccountID: account(t, pool), ProviderID: provider}
	people := &groupstest.People{}
	people.Enable(ada, bob)
	service := groups.NewService(groups.Ports{Store: s, People: people, Providers: everyAccount{}, Now: func() time.Time {
		return time.Now().UTC().Truncate(time.Microsecond)
	}})
	g, err := service.CreateManaged(t.Context(), conn, groups.Managed{ExternalID: "g", DisplayName: "Ops"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(id uuid.UUID, meanwhile func()) error {
		_, err := service.ChangeManaged(t.Context(), conn, g.ID, func(m groups.Managed) (groups.Managed, error) {
			meanwhile()
			m.Members = append(m.Members, id)
			return m, nil
		})
		return err
	}
	second := make(chan error, 1)
	err = add(ada, func() {
		go func() { second <- add(bob, func() {}) }()
		testdb.AwaitLockWait(t, pool, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	got, err := service.ManagedGroup(t.Context(), conn, g.ID)
	if err != nil || len(got.Members) != 2 {
		t.Errorf("members %v, %v; want both", got.Members, err)
	}
}

// everyAccount is a provider that manages every account.
type everyAccount struct{}

func (everyAccount) ProviderNames(context.Context) (map[uuid.UUID]string, error) { return nil, nil }

func (everyAccount) ManagedOf(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return ids, nil
}
