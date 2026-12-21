// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Rollback widens nothing (ADR 0037): a copied source, which only the
// release before reads, is what its copy is, by one rule (decide) in one
// place (follow). Every change of a copy follows it at once; each round
// follows every copy and every copied source, so it repairs what a crash
// or a failure left.

// settle copies c in one transaction under the copy lock of its id: its
// source is marked as the copy read it, the workflow stored, and the
// source set as the workflow is. A copy interrupted anywhere leaves
// nothing, and the next round copies the source again as it is then.
func (s *Service) settle(ctx context.Context, c workflows.Copy, mark func(context.Context) error) error {
	id := c.Workflow.ID
	err := s.p.Store.InCopy(ctx, id, func(ctx context.Context) error {
		st, err := s.p.Store.CopyOf(ctx, id)
		if err != nil || st.Found || st.Deleted {
			return err // another replica copied it meanwhile
		}
		if err := s.runnable(ctx, &c.Workflow); err != nil {
			return err
		}
		if err := mark(ctx); err != nil {
			return err
		}
		if _, err := s.insert(ctx, c); err != nil {
			return err
		}
		_, err = s.follow(ctx, id)
		return err
	})
	if errors.Is(err, module.ErrCopySourceGone) {
		return nil // deleted since it was listed: nothing to copy
	}
	return err
}

// runnable pauses w as ownerLost when it would run without an owner who
// may still sign in; a workspace workflow has none: its account acts, as
// the command's did.
func (s *Service) runnable(ctx context.Context, w *workflows.Workflow) error {
	if !w.Enabled || w.Workspace() {
		return nil
	}
	_, err := s.p.Accounts.PrincipalOf(ctx, w.OwnerID, zero)
	if w.OwnerID != zero && !refused(err) {
		return err
	}
	w.Enabled, w.PausedReason = false, workflows.ErrorOwnerLost
	return nil
}

// copyState is what decide reads of a copy.
type copyState int

const (
	copyNone    copyState = iota // never stored: its source is not copied
	copyDeleted                  // deleted, its source not yet
	copyHeld                     // paused as the copy left it (workflows.Held)
	copyOn                       // enabled, as it was copied
	copyOff                      // disabled, or a version written since
)

// step is what follow does to a source.
type step int

const (
	stepNone step = iota
	stepActivate
	stepPause
	stepDelete // the source, then the copy's tombstone
	stepDrop   // the held copy of a source gone
)

// decide is the one rule: a source is active while its copy runs as it
// was copied, paused (a task: deleted) while the copy is disabled or
// changed, deleted once the copy is. A held copy whose source went goes
// with it, but a person's: the copy itself deletes the task of one held
// for review or of a person gone. A source marked copied whose copy is gone
// was deleted with it: it is marked only with its copy stored.
func decide(c copyState, src module.CopySource, personal bool) step {
	switch {
	case c == copyDeleted:
		return stepDelete
	case c == copyNone && (src == module.CopySourceActive || src == module.CopySourcePaused):
		return stepDelete // marked with its copy, so its copy went
	case c == copyNone:
		return stepNone
	case src == module.CopySourceGone && c == copyHeld && !personal:
		return stepDrop
	case src == module.CopySourceGone:
		return stepNone
	case c == copyOn && src != module.CopySourceActive:
		return stepActivate
	case c != copyOn && src != module.CopySourcePaused:
		return stepPause
	}
	return stepNone
}

func stateOf(st workflows.CopyState) copyState {
	w := st.Workflow
	switch {
	case st.Deleted:
		return copyDeleted
	case !st.Found:
		return copyNone
	case workflows.Held(w):
		return copyHeld
	case w.Enabled && w.CopyLimits:
		return copyOn
	}
	return copyOff
}

// Reconcile sets the source of the copy id as the copy is, under its
// copy lock; another workflow has none and changes nothing.
func (s *Service) Reconcile(ctx context.Context, id uuid.UUID) error {
	return s.p.Store.InCopy(ctx, id, func(ctx context.Context) error {
		_, err := s.follow(ctx, id)
		return err
	})
}

// follow applies decide to the copy id and its source; the caller holds
// the copy lock. It reports whether it changed anything.
func (s *Service) follow(ctx context.Context, id uuid.UUID) (bool, error) {
	st, err := s.p.Store.CopyOf(ctx, id)
	if err != nil {
		return false, err
	}
	c := stateOf(st)
	src, err := s.source(ctx, id)
	if err != nil {
		return false, err
	}
	switch decide(c, src, st.Workflow.Personal()) {
	case stepActivate:
		return true, s.set(ctx, id, module.CopySourceActive, st.Workflow.OwnerID)
	case stepPause:
		return true, s.set(ctx, id, module.CopySourcePaused, zero)
	case stepDelete:
		if err := s.set(ctx, id, module.CopySourceGone, zero); err != nil {
			return false, err
		}
		return true, s.p.Store.EndCopy(ctx, id)
	case stepDrop:
		return true, s.drop(ctx, st.Workflow)
	}
	return false, nil
}

// source is what the webhook, command, rule or task of id is.
func (s *Service) source(ctx context.Context, id uuid.UUID) (module.CopySource, error) {
	src, err := s.p.Webhooks.CopySource(ctx, id)
	if err != nil || src != module.CopySourceGone || s.p.Rules == nil {
		return src, err
	}
	return s.p.Rules.CopySource(ctx, id)
}

// set makes the source of id to; the module that holds none of it
// changes nothing. A webhook resumed is by's, who owns its workflow.
func (s *Service) set(ctx context.Context, id uuid.UUID, to module.CopySource, by uuid.UUID) error {
	err := s.p.Webhooks.SetCopySource(ctx, id, to, by)
	if s.p.Rules != nil {
		err = errors.Join(err, s.p.Rules.SetCopySource(ctx, id, to))
	}
	return err
}

// drop deletes a held copy whose source went, so nobody enables what its
// source's person deleted, and forgets it: its source is gone already.
// Its lists hear of it.
func (s *Service) drop(ctx context.Context, w workflows.Workflow) error {
	ev := workflows.Event{WorkflowID: w.ID, ChannelID: w.ChannelID, Commands: w.Command() != ""}
	if err := s.p.Store.DropHeldCopy(ctx, w.ID, ev); err != nil {
		return err
	}
	return s.p.Store.EndCopy(ctx, w.ID)
}

// reconcile follows every copy, deleted ones too, and every copied
// source, paused or not, and returns how many it changed.
func (s *Service) reconcile(ctx context.Context) (int, error) {
	changed := 0
	one := func(ctx context.Context, id uuid.UUID) error {
		return s.p.Store.InCopy(ctx, id, func(ctx context.Context) error {
			did, err := s.follow(ctx, id)
			if did && err == nil {
				changed++
			}
			return err
		})
	}
	self := func(id uuid.UUID) uuid.UUID { return id }
	_, err := each(ctx, "copy", s.p.Store.CopyIDs, self, one)
	_, hooksErr := each(ctx, "copied webhook", s.p.Webhooks.CopiedSources, self, one)
	err = errors.Join(err, hooksErr)
	if s.p.Rules != nil {
		_, rulesErr := each(ctx, "copied rule or task", s.p.Rules.CopiedSources, self, one)
		err = errors.Join(err, rulesErr)
	}
	return changed, err
}

// Retiring is the workflows store on which each change of a copy, by a
// person, the engine or an erasure, sets its source at once (Reconcile),
// and the Integrations on which rotating a copy's token or secret does.
// A source it could not set is logged and left to the round.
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
	return r.InCopy(ctx, w.ID, func(ctx context.Context) error {
		if err := r.Store.Update(ctx, w, read, newVersion, by, ev); err != nil {
			return err
		}
		r.follow(ctx, w.ID)
		return nil
	})
}

// Delete implements workflows.Store: the copy, its tombstone and its
// source go in one transaction when they can.
func (r Retiring) Delete(ctx context.Context, id uuid.UUID, held workflows.Holds, ev workflows.Event) error {
	return r.InCopy(ctx, id, func(ctx context.Context) error {
		if err := r.Store.Delete(ctx, id, held, ev); err != nil {
			return err
		}
		r.follow(ctx, id)
		return nil
	})
}

// ErasePerson implements workflows.Store.
func (r Retiring) ErasePerson(
	ctx context.Context, userID uuid.UUID, at time.Time, held workflows.Holds,
) (paused, deleted []workflows.Workflow, err error) {
	paused, deleted, err = r.Store.ErasePerson(ctx, userID, at, held)
	if err != nil {
		return paused, deleted, err
	}
	for _, w := range slices.Concat(paused, deleted) {
		r.follow(ctx, w.ID)
	}
	return paused, deleted, nil
}

// follow reconciles id in its own savepoint, so a source it cannot set
// leaves the change of the copy standing.
func (r Retiring) follow(ctx context.Context, id uuid.UUID) {
	if err := r.Copies.Reconcile(ctx, id); err != nil {
		r.Logger.LogAttrs(ctx, slog.LevelError, "workflows copies: set the source", slog.String("workflowId", id.String()), slog.Any("error", err))
	}
}

// Rotating is the Integrations on which rotating a copy's token or
// secret, which writes its source's row, takes the copy lock and sets
// the source as the copy is, as Retiring does.
type Rotating struct {
	workflows.Integrations
	Retiring Retiring
}

// IssueWorkflowToken implements workflows.Integrations.
func (r Rotating) IssueWorkflowToken(ctx context.Context, id uuid.UUID) (integrations.WorkflowHook, error) {
	var hook integrations.WorkflowHook
	err := r.Retiring.InCopy(ctx, id, func(ctx context.Context) error {
		var err error
		if hook, err = r.Integrations.IssueWorkflowToken(ctx, id); err == nil {
			r.Retiring.follow(ctx, id)
		}
		return err
	})
	return hook, err
}

// RotateWorkflowSecret implements workflows.Integrations.
func (r Rotating) RotateWorkflowSecret(ctx context.Context, id uuid.UUID) (string, error) {
	var secret string
	err := r.Retiring.InCopy(ctx, id, func(ctx context.Context) error {
		var err error
		if secret, err = r.Integrations.RotateWorkflowSecret(ctx, id); err == nil {
			r.Retiring.follow(ctx, id)
		}
		return err
	})
	return secret, err
}
