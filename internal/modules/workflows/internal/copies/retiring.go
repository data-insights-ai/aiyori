// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies

import (
	"context"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Retiring is the workflows store on which each change of a copy, by a
// person, the engine or an erasure, sets its source at once, in the
// change's transaction. A source that cannot be paused or deleted fails
// the change, so no rollback finds it firing what the workflow stopped;
// one that cannot be resumed is logged and left to the round, as it
// fires less than its workflow meanwhile.
type Retiring struct {
	workflows.Store
	Copies *Service
	Logger *slog.Logger
}

var _ workflows.Store = Retiring{}

// Update implements workflows.Store. Only a copy as it was copied
// (CopyLimits) has a source that may still fire.
func (r Retiring) Update(ctx context.Context, w, read workflows.Workflow, newVersion bool, by uuid.UUID, ev workflows.Event) error {
	if !read.CopyLimits {
		return r.Store.Update(ctx, w, read, newVersion, by, ev)
	}
	return r.change(ctx, w.ID, func(ctx context.Context) error { return r.Store.Update(ctx, w, read, newVersion, by, ev) })
}

// Delete implements workflows.Store: the copy, its tombstone and its
// source go in one transaction.
func (r Retiring) Delete(ctx context.Context, id uuid.UUID, held workflows.Holds, ev workflows.Event) error {
	return r.change(ctx, id, func(ctx context.Context) error { return r.Store.Delete(ctx, id, held, ev) })
}

// ErasePerson implements workflows.Store. The erasure stands whatever
// its copies' sources: one not set is logged and left to the round.
func (r Retiring) ErasePerson(
	ctx context.Context, userID uuid.UUID, at time.Time, held workflows.Holds,
) (paused, deleted []workflows.Workflow, err error) {
	paused, deleted, err = r.Store.ErasePerson(ctx, userID, at, held)
	if err != nil {
		return paused, deleted, err
	}
	for _, w := range slices.Concat(paused, deleted) {
		if err := r.Copies.Reconcile(ctx, w.ID); err != nil {
			r.log(ctx, w.ID, err)
		}
	}
	return paused, deleted, nil
}

// change runs fn, the change of the copy id, and sets its source, in one
// transaction under the copy lock.
func (r Retiring) change(ctx context.Context, id uuid.UUID, fn func(ctx context.Context) error) error {
	return r.InCopy(ctx, id, func(ctx context.Context) error {
		if err := fn(ctx); err != nil {
			return err
		}
		took, err := r.Copies.followLocked(ctx, id)
		if err != nil && took == stepActivate {
			r.log(ctx, id, err)
			return nil
		}
		return err
	})
}

func (r Retiring) log(ctx context.Context, id uuid.UUID, err error) {
	r.Logger.LogAttrs(ctx, slog.LevelError, "workflows copies: set the source", slog.String("workflowId", id.String()), slog.Any("error", err))
}

// Rotating is the Integrations on which rotating a copy's token or
// secret, which writes its source's row, runs as a change of the copy
// (Retiring).
type Rotating struct {
	workflows.Integrations
	Retiring Retiring
}

// IssueWorkflowToken implements workflows.Integrations.
func (r Rotating) IssueWorkflowToken(ctx context.Context, id uuid.UUID) (integrations.WorkflowHook, error) {
	var hook integrations.WorkflowHook
	err := r.Retiring.change(ctx, id, func(ctx context.Context) error {
		var err error
		hook, err = r.Integrations.IssueWorkflowToken(ctx, id)
		return err
	})
	return hook, err
}

// RotateWorkflowSecret implements workflows.Integrations.
func (r Rotating) RotateWorkflowSecret(ctx context.Context, id uuid.UUID) (string, error) {
	var secret string
	err := r.Retiring.change(ctx, id, func(ctx context.Context) error {
		var err error
		secret, err = r.Integrations.RotateWorkflowSecret(ctx, id)
		return err
	})
	return secret, err
}
