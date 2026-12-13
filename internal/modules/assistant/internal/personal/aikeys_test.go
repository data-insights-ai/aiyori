// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

func TestCompliancesViewOfAPersonsKeysHoldsNoSecret(t *testing.T) {
	t.Parallel()
	bills, _ := assistanttest.NewBilling(assistanttest.NewRuns(), nil, nil, nil)
	ada := uuid.NewV7()
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	limit := billing.Micros(2_500_000)
	k, err := bills.CreateKey(ctx, billing.NewKey{Scope: runs.ScopePerson, Provider: "openai", Secret: "sk-openai-ada-9876"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bills.SetLimits(ctx, k.ID, &limit, nil); err != nil {
		t.Fatal(err)
	}
	keys, err := BillingKeys{bills}.PersonalKeys(t.Context(), ada)
	if err != nil || len(keys) != 1 || keys[0].Provider != "openai" || keys[0].Last4 != "9876" || *keys[0].MonthlyLimitUSD != 2.5 {
		t.Fatalf("keys %+v, %v", keys, err)
	}
	if err := (BillingKeys{bills}).ErasePerson(t.Context(), ada); err != nil {
		t.Fatal(err)
	}
	if keys, _ := (BillingKeys{bills}).PersonalKeys(t.Context(), ada); len(keys) != 0 {
		t.Errorf("left %+v", keys)
	}
}
