// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

func TestErasingAPersonDeletesTheirOwnKeysAndLimitOnly(t *testing.T) {
	w := newWorld(t, nil)
	if _, err := w.service.CreateKey(w.ada, billing.NewKey{Scope: runs.ScopePerson, Provider: "openai", Secret: "sk-openai-ada-1234"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.CreateKey(w.bob, billing.NewKey{Scope: runs.ScopePerson, Provider: "openai", Secret: "sk-openai-bob-1234"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.SetPersonLimit(w.admin, w.adaID, 5_000_000); err != nil {
		t.Fatal(err)
	}
	if keys, err := w.service.PersonalKeys(t.Context(), w.adaID); err != nil || len(keys) != 1 || keys[0].Last4 != "1234" {
		t.Fatalf("ada's keys: %+v, %v", keys, err)
	}
	for range 2 { // a deletion that stopped half way runs again
		if err := w.service.ErasePerson(t.Context(), w.adaID); err != nil {
			t.Fatal(err)
		}
	}
	if keys, _ := w.service.PersonalKeys(t.Context(), w.adaID); len(keys) != 0 {
		t.Errorf("ada's keys left: %+v", keys)
	}
	if keys, _ := w.service.PersonalKeys(t.Context(), w.bobID); len(keys) != 1 {
		t.Errorf("bob's key went too: %+v", keys)
	}
	if limits, _ := w.service.PersonLimits(w.admin); len(limits) != 0 {
		t.Errorf("ada's limit left: %+v", limits)
	}
}
