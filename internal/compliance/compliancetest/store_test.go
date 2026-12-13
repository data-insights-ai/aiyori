// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliancetest_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/compliance/compliancetest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	compliancetest.StoreContract(t, func(*testing.T) compliance.Store { return compliancetest.NewStore() })
}

// The events a transaction committed are what the service's tests read.
func TestTheFakeKeepsTheCommittedEvents(t *testing.T) {
	s := compliancetest.NewStore()
	event := compliance.Event{Type: compliance.RetentionUpdated, Topic: chat.PublicChannels}
	if err := s.InTx(t.Context(), func(ctx context.Context, tx compliance.Store) error { return tx.Emit(ctx, event) }); err != nil {
		t.Fatal(err)
	}
	if got := s.Events(); len(got) != 1 || got[0] != event {
		t.Errorf("events %+v", got)
	}
}
