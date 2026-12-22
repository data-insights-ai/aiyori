// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Personal is the module's part of a person's data: their notes and their
// name on the channels' entries, in the export as agentNotes and
// channelEntries. It erases with the parts after the core (StageData):
// notes and entries only record the person, nothing of the module writes
// as them. A demo visitor's entries go first, those of its messages and
// channels; retention removes the entries with their channel's messages.
// An erasure logs to log how many entries a legal hold keeps naming the
// person; the retention sweep erases those names once no hold keeps them,
// asking people which accounts are erased, and removes what the holds kept
// of changed and removed entries.
func Personal(s *memory.Service, log *slog.Logger, people memory.Identity) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Traces: func(ctx context.Context, e module.Erasure) error {
			return s.EraseVisitor(ctx, e.Person, e.Trace.Messages, e.Trace.Created)
		},
		Erase: func(ctx context.Context, e module.Erasure) error {
			kept, err := s.ErasePerson(ctx, e.Person)
			if err == nil && kept > 0 {
				// What a legal hold keeps, an erasure names (GDPR Art. 17(3)(e), docs/explanation/legal-holds.md).
				log.InfoContext(ctx, "erasure keeps the names on record entries a legal hold covers",
					slog.String("user", e.Person.String()), slog.Int("entries", kept))
			}
			return err
		},
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			kept, err := s.AllOf(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("agentNotes", module.All(kept.Notes, toNote))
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
			err := s.ForgetErased(ctx, people)
			errs = append(errs, err)
			err = s.ReleaseKept(ctx)
			errs = append(errs, err)
			// Apart from the expiries: a host without a retention period
			// has none, and its rejections must go all the same.
			err = s.PruneRejections(ctx, r.Now)
			errs = append(errs, err)
			return out, errors.Join(errs...)
		},
	}
}
