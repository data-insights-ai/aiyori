// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// newHarness is chat's stack on its fakes, with the channels part.
func newHarness(t *testing.T) *chattest.Stack { return chattest.NewStack(t) }
