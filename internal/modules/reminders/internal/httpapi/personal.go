// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

// Personal is the module's part of the personal data (ADR 0016): a
// person's reminders in their export, deleted with their account. It is
// StageActing: the round asks notify for the person when one falls due,
// so it stops before notify erases what they hold.
func Personal(s *reminders.Service) module.Personal {
	return module.Personal{
		Stage: module.StageActing,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.DeleteAllOf(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			all, err := s.AllOf(ctx, me)
			return func(w module.ExportWriter) { w.Items("reminders", module.All(all, exportedReminder)) }, err
		},
	}
}

func exportedReminder(r reminders.Reminder) api.ExportedReminder {
	return api.ExportedReminder{MessageId: optionalID(r.MessageID), Text: r.Text, RemindAt: r.RemindAt, CreatedAt: r.CreatedAt}
}
