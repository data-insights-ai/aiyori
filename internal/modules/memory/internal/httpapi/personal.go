// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Personal is the module's part of a person's data: their notes and their
// name on the channels' entries, in the export as assistantNotes and
// channelEntries. It erases with the parts after the core (StageData):
// notes and entries only record the person, nothing of the module writes
// as them. A demo visitor's entries go first, those of its messages and
// channels; retention removes the entries with their channel's messages.
func Personal(s *memory.Service) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Traces: func(ctx context.Context, e module.Erasure) error {
			return s.EraseVisitor(ctx, e.Person, e.Trace.Messages, e.Trace.Created)
		},
		Erase: func(ctx context.Context, e module.Erasure) error { return s.ErasePerson(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			kept, err := s.AllOf(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("assistantNotes", module.All(kept.Notes, toNote))
				w.Items("channelEntries", module.All(kept.Entries, toEntry))
			}, err
		},
		Retain: func(ctx context.Context, r module.Retention) (module.Removed, error) {
			out := module.Removed{}
			var errs []error
			for _, e := range r.Expiries {
				n, err := s.Expire(ctx, memory.Expiry{Before: e.Before, Channel: e.Channel})
				out["entries"] += n
				errs = append(errs, err)
			}
			return out, errors.Join(errs...)
		},
	}
}
