// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The relay asks the services whom it tells on its own pool: with every
// connection of the requests' pool taken, identity, built on the requests'
// pool, still lists the admins for an entry the relay publishes.
func TestTheRelayAsksTheServicesOnItsOwnPool(t *testing.T) {
	requests, name := testdb.New(t)
	s := chatWorldOn(t, requests)
	admin, _ := identity.PrincipalFrom(s.account("Admin", identity.RoleAdmin))
	var ids []uuid.UUID
	relay := onRelayPool{pools: relayPools{requests: requests, relay: testdb.Pool(t, name, "aiyori_app")},
		next: publishing(func(ctx context.Context, _ rhooutbox.Entry) (err error) {
			ids, err = s.ids.AdminIDs(ctx)
			return err
		})}

	for range requests.Pool().Config().MaxConns {
		conn, err := requests.Pool().Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(conn.Release)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := relay.Publish(ctx, rhooutbox.Entry{}); err != nil || !slices.Equal(ids, []uuid.UUID{admin.UserID}) {
		t.Errorf("admins %v, %v; want %v while the requests' pool is taken", ids, err, admin.UserID)
	}
}

// publishing is a publisher that runs a function.
type publishing func(context.Context, rhooutbox.Entry) error

// Publish implements rhooutbox.Publisher.
func (p publishing) Publish(ctx context.Context, e rhooutbox.Entry) error { return p(ctx, e) }
