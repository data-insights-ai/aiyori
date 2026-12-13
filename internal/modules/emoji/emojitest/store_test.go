// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emojitest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/emojitest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	emojitest.StoreContract(t, func(*testing.T) (emoji.Store, func() int) {
		s, n := emojitest.NewStore(), 0
		return s, func() int { n += len(s.Events()); return n }
	})
}
