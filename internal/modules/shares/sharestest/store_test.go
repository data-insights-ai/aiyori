// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sharestest_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/shares"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/sharestest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	sharestest.StoreContract(t, func(*testing.T) shares.Store { return sharestest.NewStore() })
}

// The events a transaction committed are what the service's tests read.
func TestTheFakeKeepsTheCommittedEvents(t *testing.T) {
	s := sharestest.NewStore()
	channel := uuid.NewV7()
	if err := s.InTx(t.Context(), func(ctx context.Context, tx shares.Store) error { return tx.Emit(ctx, channel) }); err != nil {
		t.Fatal(err)
	}
	if got := s.Events(); len(got) != 1 || got[0] != channel {
		t.Errorf("events %v", got)
	}
}
