// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package previewstest_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/previews"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/previewstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	previewstest.StoreContract(t, func(*testing.T) (previews.Store, func() previews.Message) {
		return previewstest.NewStore(), func() previews.Message { return previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()} }
	})
}
