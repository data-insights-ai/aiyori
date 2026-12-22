// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/members"
)

// Personal is the module's part of a person's data: the holds that name
// them as custodian, in their export as legalHolds. Their erasure empties
// what released holds recorded of them and drops them as the one who
// acted on a hold or an export; an active hold keeps them as custodian,
// which the erasure names (compliance.Hold.CustodianIn). Retention removes
// exports nobody downloaded within export.Keep, queues again those whose
// job ended before them, and copies the membership
// history of what the holds cover from the audit log before it prunes it,
// dropping what no hold covers any more (docs/explanation/legal-holds.md). It records the person and
// acts in nobody's name, so it erases after the core (StageData).
func Personal(h *holds.Service, e *export.Service, m *members.Service) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Erase: func(ctx context.Context, x module.Erasure) error {
			return errors.Join(h.ErasePerson(ctx, x.Person), e.ErasePerson(ctx, x.Person))
		},
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			custodies, err := h.Custodies(ctx, me)
			return func(w module.ExportWriter) { w.Items("legalHolds", module.All(custodies, custodyOf)) }, err
		},
		Retain: func(ctx context.Context, r module.Retention) (module.Removed, error) {
			n, err := e.Expire(ctx, r.Now)
			resumeErr := e.Resume(ctx, r.Now)
			dropped, keepErr := m.Keep(ctx)
			return module.Removed{"holdExports": n, "holdMemberChanges": dropped}, errors.Join(err, resumeErr, keepErr)
		},
	}
}

func custodyOf(c holds.Custody) api.ExportedLegalHold {
	return api.ExportedLegalHold{
		HoldId: types.UUID(c.HoldID), Matter: c.Matter, From: timePtr(c.From), To: timePtr(c.To), Since: c.Since, ReleasedAt: timePtr(c.ReleasedAt),
	}
}
