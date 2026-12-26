// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templatestest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	templatestest.StoreContract(t, func(*testing.T) applying.Store { return &templatestest.Store{} })
}

func TestTheFakeHoldsTheWrittenContract(t *testing.T) {
	templatestest.WrittenContract(t, func(*testing.T) templatestest.WrittenStore { return &templatestest.Store{} })
}
