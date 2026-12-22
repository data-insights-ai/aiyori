// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauthgrants_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest/contract"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest/contract/oauthgrants"
)

func TestTheFakeHoldsTheContractOfGrants(t *testing.T) {
	oauthgrants.Run(t, func(*testing.T) contract.Store { return identitytest.NewStore() })
}
