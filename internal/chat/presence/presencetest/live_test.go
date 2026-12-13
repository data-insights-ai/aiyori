// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presencetest_test

import (
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/presence/presencetest"
)

var (
	_ presence.Live      = (*presencetest.Live)(nil)
	_ presence.Publisher = (*presencetest.Publisher)(nil)
)
