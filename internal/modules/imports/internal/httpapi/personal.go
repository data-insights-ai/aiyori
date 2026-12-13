// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"strings"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// Personal is the module's part of a person's data: the accounts in other
// systems they were imported from, in the export as importedAccounts and
// forgotten with the account, and the archives retention deletes. What
// an import gave by them (a reaction, an acknowledgement) and which of
// their settings it brought are bookkeeping of what came over from
// another system, not data about them, and stay out of the export (the
// reactions and acknowledgements themselves are chat's); they go with
// the account, and those of a message with the message. It
// erases before chat (StageActing): a running import writes messages as
// the people it brings, so its records of the person go first and no
// later step writes under the erased account.
func Personal(s *imports.Service) module.Personal {
	return module.Personal{
		Stage: module.StageActing,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.EraseMember(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			imported, err := s.ImportedAs(ctx, me)
			return func(w module.ExportWriter) { w.Items("importedAccounts", module.All(imported, importedAccount)) }, err
		},
		Retain: func(ctx context.Context, r module.Retention) (module.Removed, error) {
			n, err := s.ExpireArchives(ctx, r.Now)
			return module.Removed{"archives": n}, err
		},
	}
}

// importedAccount is an account in another system the person was imported
// from: Mattermost's username under its team.
func importedAccount(o imports.Object) api.ExportedImportedAccount {
	system, team, _ := strings.Cut(o.Namespace, "/")
	return api.ExportedImportedAccount{
		System: api.ExportedImportedAccountSystem(system), Team: team, Kind: api.ExportedImportedAccountKind(o.Kind), Key: o.Key, ImportId: types.UUID(o.RunID),
	}
}
