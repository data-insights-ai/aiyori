// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/importstest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/httpapi"
)

// A person's export lists the accounts they were imported from, as the
// contract describes them, and their erasure forgets them before chat
// erases their messages.
func TestThePersonalPartExportsAndErasesTheImportedAccounts(t *testing.T) {
	store := importstest.NewStore()
	person, run := uuid.NewV7(), uuid.NewV7()
	if err := store.PutObject(t.Context(), imports.Object{Namespace: "mattermost/acme", Kind: "user", Key: "ada", TargetID: person, RunID: run}); err != nil {
		t.Fatal(err)
	}
	part := httpapi.Personal(imports.NewService(imports.Ports{Store: store}, imports.DefaultSettings))
	if part.Stage != module.StageActing {
		t.Error("imports erases after chat: a running import could still write as the person")
	}
	got := moduletest.Export(t, "imports", part, person)
	want := api.ExportedImportedAccount{System: "mattermost", Team: "acme", Kind: "user", Key: "ada", ImportId: types.UUID(run)}
	if len(got.ImportedAccounts) != 1 || got.ImportedAccounts[0] != want {
		t.Errorf("exported %+v", got.ImportedAccounts)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	if got := moduletest.Export(t, "imports", part, person); len(got.ImportedAccounts) != 0 {
		t.Errorf("after the erasure %+v", got.ImportedAccounts)
	}
}
