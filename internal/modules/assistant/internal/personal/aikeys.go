// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
)

// BillingKeys is the assistant part's view of billing: a person's own keys as the
// export shows them, and their deletion with the account.
type BillingKeys struct{ Bills *billing.Service }

// PersonalKeys implements AIKeys.
func (a BillingKeys) PersonalKeys(ctx context.Context, userID uuid.UUID) ([]AIKey, error) {
	keys, err := a.Bills.PersonalKeys(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]AIKey, len(keys))
	for i, k := range keys {
		out[i] = AIKey{Provider: k.Provider, Last4: k.Last4, CreatedAt: k.CreatedAt}
		if k.MonthlyLimit != nil {
			out[i].MonthlyLimitUSD = new(k.MonthlyLimit.USD())
		}
	}
	return out, nil
}

// ErasePerson implements AIKeys.
func (a BillingKeys) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	return a.Bills.ErasePerson(ctx, userID)
}
