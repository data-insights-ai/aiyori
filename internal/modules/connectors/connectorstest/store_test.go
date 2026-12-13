// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
)

// The fake holds the contract; an event's module event counts as one of
// its own, as the outbox holds it.
func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	connectorstest.StoreContract(t, func(*testing.T) (connectors.Store, connectorstest.Written) {
		s := connectorstest.NewConnectors()
		return s, func() (int, []uuid.UUID) {
			n := 0
			for _, e := range s.Events() {
				n++
				if e.Module != nil {
					n++
				}
			}
			return n, s.Removed()
		}
	})
}
