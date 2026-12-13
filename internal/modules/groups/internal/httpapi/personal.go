// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
)

// Personal is the module's part of a person's data: the groups they are
// in, in the export as groups, which their erasure leaves. It erases with the
// parts after the core (StageData): a membership only records the person,
// and nothing of the module writes as them. A demo visitor's groups go
// too, before identity forgets the visitor's account.
func Personal(s *groups.Service) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.EraseMember(ctx, e.Person, e.Visitor) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			in, err := s.MemberOf(ctx, me)
			return func(w module.ExportWriter) { w.Items("groups", module.All(in, exported)) }, err
		},
	}
}

func exported(g groups.Group) api.ExportedGroup {
	return api.ExportedGroup{Id: types.UUID(g.ID), Handle: g.Handle, DisplayName: g.DisplayName}
}
