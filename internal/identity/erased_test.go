// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// An erased account is a person's row without an address or an id
// identity no longer knows; a person with an address, an assistant and a
// service account, which have none, are not.
func TestErasedAmongNamesTheErasedAccounts(t *testing.T) {
	erased, unknown, person, bot, service := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	known := []identity.User{
		{ID: erased, Kind: identity.KindPerson}, {ID: person, Kind: identity.KindPerson, Email: "ada@example.org"},
		{ID: bot, Kind: identity.KindAssistant}, {ID: service, Kind: identity.KindService},
	}

	got := identity.ErasedAmong([]uuid.UUID{erased, unknown, person, bot, service}, known)
	if !slices.Equal(got, []uuid.UUID{erased, unknown}) {
		t.Errorf("erased %v, want %v and %v", got, erased, unknown)
	}
}
