// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package cores

import "testing"

// A provider ending many sessions at once sends its logout tokens from one
// address: the address limit must carry its whole budget of verified tokens.
func TestOneAddressCarriesAProvidersWholeLogoutBudget(t *testing.T) {
	t.Parallel()
	if LogoutAddressRate < LogoutRate {
		t.Fatalf("%d logouts a minute per address cut a provider's budget of %d", LogoutAddressRate, LogoutRate)
	}
}
