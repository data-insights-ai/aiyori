// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"iter"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Personal is the module's part of a person's data: the documents they
// created and the commits they sent. Erasing drops their name and keeps the
// text, as for a channel's messages; nothing of the module writes as them
// (StageData).
func Personal(s *documents.Service) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.ErasePerson(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			created, err := s.CreatedBy(ctx, me)
			if err != nil {
				return nil, err
			}
			return func(w module.ExportWriter) {
				w.Items("documents", module.All(created, toDocument))
				w.Items("documentChanges", changes(s.CommitsBy(ctx, me)))
				w.Items("sealedDocumentEntries", module.Each(s.SealedBy(ctx, me), toSealedAuthorship))
			}, nil
		},
		// The devices seal what retention lets go again in time.
		Retain: func(ctx context.Context, r module.Retention) (module.Removed, error) {
			return nil, s.MarkDue(ctx, r.Now, r.Expiries)
		},
	}
}

// changes writes each commit as the API has it, one at a time.
func changes(commits iter.Seq2[documents.Commit, error]) iter.Seq2[any, error] {
	return func(yield func(any, error) bool) {
		for c, err := range commits {
			var out api.DocumentCommit
			if err == nil {
				out, err = toCommit(c)
			}
			if !yield(out, err) || err != nil {
				return
			}
		}
	}
}
