// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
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
			CopyLimits: true,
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
		if err := confirmCopy(ctx, q, c, 1, w.CreatedAt); err != nil {
			return err
		}
		if c.Place == (uuid.UUID{}) || w.AccountID == (uuid.UUID{}) {
			return nil
		}
		return q.InsertAccountPlace(ctx, gen.InsertAccountPlaceParams{AccountID: w.AccountID, ChannelID: c.Place})
	}, copyEvent(c))
	return added, err
}

// SettleCopy implements workflows.Store.
func (s *Store) SettleCopy(ctx context.Context, id uuid.UUID, reason string) error {
	return s.q(ctx).SettleCopy(ctx, gen.SettleCopyParams{ID: id, Reason: reason})
}

// copyEvent is what a copy tells: a person's own workflow paused for
// review reaches their list of workflows, their Waiting for you list and,
// with its notice, them.
func copyEvent(c workflows.Copy) workflows.Event {
	w := c.Workflow
	if !w.Personal() {
		return workflows.Event{WorkflowID: w.ID, ChannelID: w.ChannelID, Notices: c.Notices, Commands: w.Command() != ""}
	}
	return workflows.Event{
		WorkflowID: w.ID, PersonID: w.OwnerID, Notices: c.Notices, Review: w.PausedReason == workflows.ErrorReview,
	}
}

// confirmCopy records who enabled version of c's workflow and, for one
// confirmed, who confirmed its calls: its owner, or the upgrade for a
// workspace workflow (workflows.ByUpgrade).
func confirmCopy(ctx context.Context, q *gen.Queries, c workflows.Copy, version int, at time.Time) error {
	w := c.Workflow
	w.Version = version
	by := cmp.Or(w.OwnerID, c.By)
	if err := setEnabler(ctx, q, w, by, at); err != nil {
		return err
	}
	confirmer := by
	if w.Workspace() {
		confirmer = workflows.ByUpgrade
	}
	if !c.Confirmed || confirmer == (uuid.UUID{}) {
		return nil
	}
	return q.InsertConfirmation(ctx, gen.InsertConfirmationParams{WorkflowID: w.ID, Version: version32(version), ConfirmedBy: confirmer, ConfirmedAt: at})
}

// RefreshCopy implements workflows.Store: a copy only the copy wrote and
// that does not run yet takes c's definition, when it differs or its
// owner changed, as a new version, and c's owner and pause. One a person
// enabled, disabled or wrote a version of stays theirs: it gets no
// version and no confirmation. Its lists hear of it, and a copy newly
// held for review tells its person, as InsertCopy does.
func (s *Store) RefreshCopy(ctx context.Context, c workflows.Copy) error {
	w := c.Workflow
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		held, err := q.HeldCopyForRefresh(ctx, w.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // running, gone, or touched by a person: theirs now
		}
		if err != nil {
			return err
		}
		if err := s.refresh(ctx, q, c, held); err != nil {
			return err
		}
		ev := copyEvent(c)
		if maybe.Value(held.PausedReason) == workflows.ErrorReview {
			ev.Notices = nil                         // told when it was first held for review
			ev.Review = ev.PersonID != (uuid.UUID{}) // and leaves Waiting for you if no longer held so
		}
		return s.tell(ctx, ev)
	})
}

// refresh writes c into the held copy read as held.
func (s *Store) refresh(ctx context.Context, q *gen.Queries, c workflows.Copy, held gen.HeldCopyForRefreshRow) error {
	w := c.Workflow
	def, err := q.VersionOf(ctx, gen.VersionOfParams{WorkflowID: w.ID, Version: held.Version})
	if err != nil {
		return err
	}
	ownerID, _ := rowOwner(w)
	params := gen.RefreshCopiedWorkflowParams{
		ID: w.ID, Version: held.Version, PausedReason: maybe.Of(w.PausedReason), UpdatedAt: w.CreatedAt,
		OwnerID: ownerID, AccountID: nullable(w.AccountID),
	}
	// A new owner (a webhook resumed in the release before) enables and
	// confirms a version of their own, as the copy of their webhook.
	if sameJSON(def, w.Definition) && maybe.Value(held.Owner) == w.OwnerID {
		_, err := q.RefreshCopiedWorkflow(ctx, params)
		return err
	}
	next, now := int(held.Version)+1, w.CreatedAt
	err = q.InsertVersion(ctx, gen.InsertVersionParams{
		WorkflowID: w.ID, Version: version32(next), Definition: w.Definition, CreatedBy: nullable(w.OwnerID), CreatedAt: now,
	})
	if err != nil {
		return err
	}
	params.Version = version32(next)
	if _, err := q.RefreshCopiedWorkflow(ctx, params); err != nil {
		return err
	}
	return confirmCopy(ctx, q, c, next, now)
}

// sameJSON reports whether a and b hold the same JSON value, as jsonb
// keeps it in its own order.
func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// DropHeldCopy implements workflows.Store: a copy only the copy wrote
// (HeldCopyForRefresh), which never ran, goes as Delete takes a workflow,
// with ev; one a person enabled, disabled or wrote a version of meanwhile
// stays, and nothing is told.
func (s *Store) DropHeldCopy(ctx context.Context, id uuid.UUID, ev workflows.Event) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.LockWorkflowRuns(ctx, id); err != nil {
			return err
		}
		held, err := q.HeldCopyForRefresh(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && held.CopyMarked && held.Personal {
			// Touched by a person: theirs. Or a person's copy of a recurring
			// task marked meanwhile, whose task the copy itself retired.
			return nil
		}
		if err != nil {
			return err
		}
		accounts, err := removeWorkflows(ctx, q, []uuid.UUID{id}, records.HeldScope{})
		if err != nil {
			return err
		}
		if len(accounts) > 0 {
			tx, _ := pgxbackend.TxFromContext(ctx)
			if err := s.queue.RetireTx(ctx, tx, accounts[0], id); err != nil {
				return err
			}
		}
		return s.tell(ctx, ev)
	})
}

// HeldCopies implements workflows.Store.
func (s *Store) HeldCopies(ctx context.Context, after uuid.UUID, limit int) ([]workflows.HeldCopy, error) {
	rows, err := s.q(ctx).HeldCopies(ctx, gen.HeldCopiesParams{After: after, Lim: safecast.IntToInt32(limit)})
	out := make([]workflows.HeldCopy, len(rows))
	for i, r := range rows {
		out[i] = workflows.HeldCopy{ID: r.ID, SourceMarked: r.CopyMarked}
	}
	return out, err
}

// MarkCopySource implements workflows.Store.
func (s *Store) MarkCopySource(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).MarkCopySource(ctx, id)
}
