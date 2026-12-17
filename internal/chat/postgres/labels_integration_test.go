// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Two admins who create the hundredth label at once: one gets it, the
// other is refused, as each counts the labels under the set's lock.
func TestTwoAdminsAtOnceCreateNoHundredAndFirstLabel(t *testing.T) {
	pool, _ := testdb.New(t)
	store := testdb.ChatStore(pool)
	set := labels.New(chat.NewService(store, chattest.Accounts{}, membackend.New()), store)
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	for i := range labels.MaxLabels - 1 {
		if _, err := set.Create(admin, "label "+strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
	}
	// The set's lock is held while both start, so both wait for it.
	holder, err := pool.Pool().Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Rollback(context.Background()) })
	if _, err := holder.Exec(context.Background(), `SELECT pg_advisory_xact_lock(hashtextextended('chat.labels', 0))`); err != nil {
		t.Fatal(err)
	}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = set.Create(admin, "last "+strconv.Itoa(i))
		})
	}
	testdb.AwaitLockWait(t, pool, 2)
	if err := holder.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	refused := 0
	for _, err := range errs {
		switch {
		case errors.Is(err, chat.ErrConflict):
			refused++
		case err != nil:
			t.Fatal(err)
		}
	}
	all, err := set.Labels(admin)
	if err != nil || refused != 1 || len(all) != labels.MaxLabels {
		t.Errorf("%d refused, %d labels, %v; want 1 and %d", refused, len(all), err, labels.MaxLabels)
	}
}
