// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// InsertCopy implements workflows.Store: the workflow, its first version,
// who enabled and confirmed it and its account's place, in one
// transaction, so a copy that stops halfway leaves none of it.
func (s *Store) InsertCopy(ctx context.Context, c workflows.Copy) (bool, error) {
	w := c.Workflow
	added := false
	err := s.inTx(ctx, func(q *gen.Queries) error {
		ownerID, personID := rowOwner(w)
		n, err := q.InsertCopiedWorkflow(ctx, gen.InsertCopiedWorkflowParams{
			ID: w.ID, Scope: string(w.Scope), ChannelID: rowChannel(w), OwnerID: ownerID, PersonID: personID, Name: w.Name,
			Enabled: w.Enabled, CreatedAt: w.CreatedAt, AccountID: nullable(w.AccountID), PausedReason: maybe.Of(w.PausedReason),
		})
		if err != nil || n == 0 {
			return nameTaken(err)
		}
		added = true
		err = q.InsertVersion(ctx, gen.InsertVersionParams{
			WorkflowID: w.ID, Version: 1, Definition: w.Definition, CreatedBy: nullable(w.OwnerID), CreatedAt: w.CreatedAt,
		})
		if err != nil {
			return err
		}
		by := cmp.Or(w.OwnerID, c.By)
		if err := setEnabler(ctx, q, w, by, w.CreatedAt); err != nil {
			return err
		}
		if c.Confirmed && by != (uuid.UUID{}) {
			err := q.InsertConfirmation(ctx, gen.InsertConfirmationParams{WorkflowID: w.ID, Version: 1, ConfirmedBy: by, ConfirmedAt: w.CreatedAt})
			if err != nil {
				return err
			}
		}
		if c.Place == (uuid.UUID{}) || w.AccountID == (uuid.UUID{}) {
			return nil
		}
		return q.InsertAccountPlace(ctx, gen.InsertAccountPlaceParams{AccountID: w.AccountID, ChannelID: c.Place})
	})
	return added, err
}

// SettleCopy implements workflows.Store.
func (s *Store) SettleCopy(ctx context.Context, id uuid.UUID, reason string) error {
	return s.q(ctx).SettleCopy(ctx, gen.SettleCopyParams{ID: id, Reason: reason})
}
