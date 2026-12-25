// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"iter"
	"log/slog"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Personal is the module's part of a person's data: the documents they
// created, the commits they sent, the versions they wrote in and
// automation's edits they asked for or accepted; their
// comments are messages, which chat exports. Erasing drops their name and
// keeps the text, as for a channel's messages; nothing of the module writes
// as them (StageData). It logs to log how many documents a legal hold keeps
// with the name, which the retention sweep drops once no hold keeps them,
// asking people which accounts are erased.
func Personal(s *documents.Service, log *slog.Logger, people identity.Erasures) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Traces: func(ctx context.Context, e module.Erasure) error {
			return s.EraseVisitor(ctx, e.Trace.Messages, e.Trace.Created)
		},
		Erase: func(ctx context.Context, e module.Erasure) error {
			kept, err := s.ErasePerson(ctx, e.Person)
			if err == nil && kept > 0 {
				// What a legal hold keeps, an erasure names (GDPR Art. 17(3)(e), docs/explanation/legal-holds.md).
				log.InfoContext(ctx, "erasure keeps the name on documents a legal hold covers",
					slog.String("user", e.Person.String()), slog.Int("documents", kept))
			}
			return err
		},
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			created, err := s.CreatedBy(ctx, me)
			if err != nil {
				return nil, err
			}
			return func(w module.ExportWriter) {
				w.Items("documents", module.All(created, toDocument))
				w.Items("documentChanges", changes(s.CommitsBy(ctx, me)))
				w.Items("sealedDocumentEntries", module.Each(s.SealedBy(ctx, me), toSealedAuthorship))
				w.Items("documentVersions", module.Each(s.VersionsBy(ctx, me), func(v documents.Version) api.DocumentAuthorship {
					return api.DocumentAuthorship{DocumentId: types.UUID(v.DocumentID), Version: v.Version, CreatedAt: v.At}
				}))
				w.Items("documentEdits", module.Each(s.EditsBy(ctx, me), func(e documents.Edit) api.DocumentEditRecord {
					return api.DocumentEditRecord{
						DocumentId: types.UUID(e.DocumentID), EditId: types.UUID(e.ID), Suggested: e.Suggested, Rejected: e.Rejected,
						Asked: e.For == me, Accepted: e.AcceptedBy == me, CreatedAt: e.At,
					}
				}))
			}, nil
		},
		Retain: func(ctx context.Context, r module.Retention) (module.Removed, error) {
			n, err := s.Expire(ctx, r.Now, r.Expiries)
			// The devices seal what retention lets go again in time.
			dueErr := s.MarkDue(ctx, r.Now, r.Expiries)
			forgetErr := s.ForgetErased(ctx, people)
			return module.Removed{"documents": n.Documents, "documentsPruned": n.Pruned}, errors.Join(err, dueErr, forgetErr)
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
