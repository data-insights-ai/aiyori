// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// The drafts (workflows.drafts), apart from the workflows, and what waits
// for a person to check and enable: them and the copies paused for review.

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// draftEvent tells the person alone that one of their drafts changed: their
// lists and their Waiting for you.
func draftEvent(d workflows.Workflow) workflows.Event {
	return workflows.Event{PersonID: d.OwnerID, WorkflowID: d.ID, Review: true}
}

// InsertDraft implements workflows.DraftStore: it counts and adds under the
// person's lock, so two at once cannot pass limit.
func (s *Store) InsertDraft(ctx context.Context, d workflows.Workflow, limit int) error {
	found, err := foundOf(d)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(q *gen.Queries) error {
		if err := q.LockDrafts(ctx, d.OwnerID); err != nil {
			return err
		}
		n, err := q.CountDrafts(ctx, d.OwnerID)
		if err != nil {
			return err
		}
		if n >= int64(limit) {
			return fmt.Errorf("%w: %d proposed workflows wait for this person already; they enable or delete one first", workflows.ErrConflict, limit)
		}
		return q.InsertDraft(ctx, gen.InsertDraftParams{
			ID: d.ID, PersonID: d.OwnerID, ChannelID: nullable(d.ChannelID), Name: d.Name, Definition: d.Definition,
			Autonomy: string(autonomyOf(d)), Version: safecast.IntToInt32(d.Version), ProposedBy: nullable(d.Proposal.By), ForeignInput: found,
			CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		})
	}, draftEvent(d))
}

// foundOf is d's foreign input as the row keeps it, without the fields
// that hold each value: those follow the definition.
func foundOf(d workflows.Workflow) ([]byte, error) {
	out := make([]foreign.Found, len(d.Proposal.Foreign))
	for i, f := range d.Proposal.Foreign {
		out[i] = f.Found
	}
	return json.Marshal(out)
}

func toDraft(r gen.WorkflowsDraft) (workflows.Workflow, error) {
	var found []foreign.Found
	if err := json.Unmarshal(r.ForeignInput, &found); err != nil {
		return workflows.Workflow{}, fmt.Errorf("read a draft's foreign input: %w", err)
	}
	d := workflows.Workflow{
		ID: r.ID, Scope: draftScope(r.ChannelID), ChannelID: orZero(r.ChannelID), OwnerID: r.PersonID, Name: r.Name, Definition: r.Definition,
		Autonomy: identity.Autonomy(r.Autonomy), Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Proposal: &workflows.Proposal{By: orZero(r.ProposedBy), At: r.CreatedAt},
	}
	for _, f := range found {
		d.Proposal.Foreign = append(d.Proposal.Foreign, workflows.ForeignInput{Found: f})
	}
	return d, nil
}

// draftScope is a draft's scope: a channel's, or the person's own.
func draftScope(channelID *uuid.UUID) workflows.Scope {
	if channelID == nil {
		return workflows.ScopePerson
	}
	return workflows.ScopeChannel
}

// DraftOf implements workflows.DraftStore.
func (s *Store) DraftOf(ctx context.Context, person, id uuid.UUID) (workflows.Workflow, error) {
	r, err := s.q(ctx).Draft(ctx, gen.DraftParams{PersonID: person, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Workflow{}, workflows.ErrNotFound
	}
	if err != nil {
		return workflows.Workflow{}, err
	}
	return toDraft(r)
}

// DraftsOf implements workflows.DraftStore.
func (s *Store) DraftsOf(ctx context.Context, person uuid.UUID) ([]workflows.Workflow, error) {
	rows, err := s.q(ctx).DraftsOf(ctx, person)
	if err != nil {
		return nil, err
	}
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		if out[i], err = toDraft(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// UpdateDraft implements workflows.DraftStore.
func (s *Store) UpdateDraft(ctx context.Context, d workflows.Workflow, read int) error {
	found, err := foundOf(d)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(q *gen.Queries) error {
		n, err := q.UpdateDraft(ctx, gen.UpdateDraftParams{
			PersonID: d.OwnerID, ID: d.ID, Version: safecast.IntToInt32(read), Name: d.Name, Definition: d.Definition,
			Autonomy: string(autonomyOf(d)), ForeignInput: found, UpdatedAt: d.UpdatedAt,
		})
		if err == nil && n == 0 {
			return workflows.ErrStale
		}
		return err
	}, draftEvent(d))
}

// DeleteDraft implements workflows.DraftStore.
func (s *Store) DeleteDraft(ctx context.Context, person, id uuid.UUID) error {
	return s.inTx(ctx, func(q *gen.Queries) error {
		n, err := q.DeleteDraft(ctx, gen.DeleteDraftParams{PersonID: person, ID: id})
		if err == nil && n == 0 {
			return workflows.ErrNotFound
		}
		return err
	}, draftEvent(workflows.Workflow{ID: id, OwnerID: person}))
}

// EnableDraft implements workflows.DraftStore.
func (s *Store) EnableDraft(ctx context.Context, w workflows.Workflow, read, limit int, ev workflows.Event) error {
	return s.inTx(ctx, func(q *gen.Queries) error {
		n, err := q.TakeDraft(ctx, gen.TakeDraftParams{PersonID: w.OwnerID, ID: w.ID, Version: safecast.IntToInt32(read)})
		if err != nil {
			return err
		}
		if n == 0 {
			return workflows.ErrStale
		}
		return insertWorkflow(ctx, q, w, limit)
	}, ev, draftEvent(w))
}

// ExpireDrafts implements workflows.DraftStore.
func (s *Store) ExpireDrafts(ctx context.Context, before time.Time, limit int) ([]workflows.Workflow, error) {
	var gone []workflows.Workflow
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).ExpireDrafts(ctx, gen.ExpireDraftsParams{Before: before, RowLimit: safecast.IntToInt32(limit)})
		if err != nil {
			return err
		}
		gone = nil
		for _, r := range rows {
			d := goneDraft(r)
			if err := s.tell(ctx, draftEvent(d)); err != nil {
				return err
			}
			gone = append(gone, d)
		}
		return nil
	})
	return gone, err
}

// goneDraft is a deleted draft by its ids alone; its empty Proposal says
// that it was one.
func goneDraft(r gen.ExpireDraftsRow) workflows.Workflow {
	return workflows.Workflow{
		ID: r.ID, Scope: draftScope(r.ChannelID), ChannelID: orZero(r.ChannelID), OwnerID: r.PersonID, Version: int(r.Version),
		Proposal: &workflows.Proposal{},
	}
}

// eraseDrafts deletes the drafts proposed to userID and returns them, and
// takes them off those they proposed.
func eraseDrafts(ctx context.Context, q *gen.Queries, userID uuid.UUID) ([]workflows.Workflow, error) {
	rows, err := q.EraseDraftsOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		out[i] = goneDraft(gen.ExpireDraftsRow(r))
	}
	return out, q.UnnameDrafts(ctx, &userID)
}

// Reviewing implements workflows.AskStore.
func (s *Store) Reviewing(
	ctx context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int,
) ([]workflows.Review, error) {
	if afterAt.IsZero() {
		afterAt = time.Unix(0, 0)
	}
	rows, err := s.q(ctx).Reviewing(ctx, gen.ReviewingParams{
		PersonID: person, ChannelID: channelID, AfterAt: afterAt, AfterID: afterID, RowLimit: safecast.IntToInt32(limit),
	})
	out := make([]workflows.Review, len(rows))
	for i, r := range rows {
		out[i] = toReview(r)
	}
	return out, err
}

// ReviewingOne implements workflows.AskStore.
func (s *Store) ReviewingOne(ctx context.Context, person, id uuid.UUID) (workflows.Review, error) {
	r, err := s.q(ctx).ReviewingOne(ctx, gen.ReviewingOneParams{PersonID: person, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Review{}, workflows.ErrNotFound
	}
	return toReview(gen.ReviewingRow(r)), err
}

func toReview(r gen.ReviewingRow) workflows.Review {
	return workflows.Review{
		WorkflowID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt, Draft: r.Draft, ProposedBy: orZero(r.ProposedBy), ChannelID: orZero(r.ChannelID),
	}
}
