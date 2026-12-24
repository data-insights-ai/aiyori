// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// A person's data in the workflows: what they own and wrote, and its
// erasure.

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// OwnedBy implements workflows.Store.
func (s *Store) OwnedBy(ctx context.Context, userID uuid.UUID) ([]workflows.Workflow, error) {
	rows, err := s.q(ctx).OwnedWorkflows(ctx, userID)
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		out[i] = toWorkflow(gen.WorkflowRow(r))
	}
	return out, err
}

// PersonWorkflows implements workflows.Store.
func (s *Store) PersonWorkflows(ctx context.Context, userID uuid.UUID) ([]workflows.Workflow, error) {
	rows, err := s.q(ctx).PersonWorkflows(ctx, &userID)
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		out[i] = toWorkflow(gen.WorkflowRow(r))
	}
	return out, err
}

// VersionsBy implements workflows.Store.
func (s *Store) VersionsBy(ctx context.Context, userID uuid.UUID) ([]workflows.WrittenVersion, error) {
	rows, err := s.q(ctx).VersionsBy(ctx, &userID)
	out := make([]workflows.WrittenVersion, len(rows))
	for i, r := range rows {
		out[i] = workflows.WrittenVersion{WorkflowID: r.WorkflowID, Number: int(r.Version), CreatedAt: r.CreatedAt}
	}
	return out, err
}

// unname takes an erased person's id off the versions they wrote, the
// policy and the channels' limits they set.
func unname(ctx context.Context, q *gen.Queries, userID uuid.UUID) error {
	if err := q.UnnameVersions(ctx, &userID); err != nil {
		return err
	}
	if err := q.UnnamePolicy(ctx, &userID); err != nil {
		return err
	}
	if err := q.UnnameConfirmations(ctx, userID); err != nil {
		return err
	}
	if err := q.UnnameEnablers(ctx, userID); err != nil {
		return err
	}
	return q.UnnameChannelLimits(ctx, &userID)
}

// ErasePerson implements workflows.Store: the delete, the pause, the
// unnaming and every changed workflow's event commit together, under
// chat.holds shared: what a legal hold keeps stays (docs/explanation/legal-holds.md). It first takes the
// runs lock of every workflow it changes, in the order of their ids, as
// a move of their runs takes it before any row.
func (s *Store) ErasePerson(ctx context.Context, userID uuid.UUID, at time.Time, held workflows.Holds) (paused, deleted []workflows.Workflow, err error) {
	err = s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		h, err := holdsIn(ctx, q, held)
		if err != nil {
			return err
		}
		if err := eraseWaiting(ctx, q, userID); err != nil {
			return err
		}
		ids, err := q.WorkflowsOfPerson(ctx, userID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := q.LockWorkflowRuns(ctx, id); err != nil {
				return err
			}
		}
		if deleted, err = deleteAllOwn(ctx, q, userID, h); err != nil {
			return err
		}
		var evs []workflows.Event
		if paused, evs, err = pauseOwned(ctx, q, userID, at); err != nil {
			return err
		}
		if err := unname(ctx, q, userID); err != nil {
			return err
		}
		erased := gen.EraseRunsOfParams{
			UserID: userID, At: at, HeldChannels: h.Channels, Custodians: h.Custodians,
			WordKeys: workflows.WordKeys, ValuesPrefix: workflows.ValuesPrefix,
		}
		if err := q.EraseRunsOf(ctx, erased); err != nil {
			return err
		}
		return s.inTx(ctx, func(*gen.Queries) error { return nil }, evs...)
	})
	return paused, deleted, err
}

// deleteAllOwn deletes the person's own workflows and their drafts.
func deleteAllOwn(ctx context.Context, q *gen.Queries, userID uuid.UUID, h records.HeldScope) ([]workflows.Workflow, error) {
	own, err := deleteOwn(ctx, q, userID, h)
	if err != nil {
		return nil, err
	}
	drafts, err := eraseDrafts(ctx, q, userID)
	return append(own, drafts...), err
}

// pauseOwned pauses the channels' workflows the person owned, and
// returns those that ran and every changed one's event.
func pauseOwned(ctx context.Context, q *gen.Queries, userID uuid.UUID, at time.Time) (paused []workflows.Workflow, evs []workflows.Event, err error) {
	rows, err := q.PauseOwned(ctx, gen.PauseOwnedParams{OwnerID: &userID, At: at})
	if err != nil {
		return nil, nil, err
	}
	for _, r := range rows {
		// Each lost its owner, which the channel's list shows.
		// One that ran leaves the menus if it had a command; an erasure
		// is rare, so its menus refetch without reading the definition.
		evs = append(evs, workflows.Event{ChannelID: r.ChannelID, WorkflowID: r.ID, Commands: r.WasEnabled})
		if !r.WasEnabled {
			continue // it did not run: nothing paused to audit
		}
		paused = append(paused, workflows.Workflow{ID: r.ID, ChannelID: r.ChannelID, Scope: workflows.ScopeChannel})
	}
	return paused, evs, nil
}

// eraseWaiting takes the questions and the calls that wait for userID:
// nobody is asked any more.
func eraseWaiting(ctx context.Context, q *gen.Queries, userID uuid.UUID) error {
	if err := q.EraseAsked(ctx, userID); err != nil {
		return err
	}
	return q.EraseUnconfirmed(ctx, userID)
}
