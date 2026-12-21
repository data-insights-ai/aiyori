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
// with it if it never ran (drop), but a person's: the copy itself deletes the task of one held
// for review or of a person gone. A source marked copied whose copy is gone
// was deleted with it: it is marked only with its copy stored.
func decide(c copyState, src module.CopySource, personal bool) step {
	if src == module.CopySourcePrivileged {
		src = module.CopySourceActive
	}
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
	_, err := s.followLocked(ctx, id)
	return err
}

// followLocked runs follow under the copy lock of id, in a savepoint of a
// transaction ctx carries, and returns the step it took or tried.
func (s *Service) followLocked(ctx context.Context, id uuid.UUID) (step, error) {
	var took step
	err := s.p.Store.InCopy(ctx, id, func(ctx context.Context) error {
		var err error
		took, err = s.follow(ctx, id)
		return err
	})
	return took, err
}

// follow applies decide to the copy id and its source; the caller holds
// the copy lock. It returns the step it took, or tried when it fails;
// stepNone when nothing changed.
func (s *Service) follow(ctx context.Context, id uuid.UUID) (step, error) {
	st, err := s.p.Store.CopyOf(ctx, id)
	if err != nil {
		return stepNone, err
	}
	c, err := s.running(ctx, st)
	if err != nil {
		return stepNone, err
	}
	src, err := s.source(ctx, id)
	if err != nil {
		return stepNone, err
	}
	took := decide(c, src, st.Workflow.Personal())
	if took == stepNone && c == copyOn && src == module.CopySourcePrivileged {
		// Its owner may have stopped being an admin since it was resumed.
		may, err := s.mayReachInternal(ctx, id)
		if err != nil || may {
			return stepNone, err
		}
		took = stepActivate
	}
	switch took {
	case stepActivate:
		return took, s.activate(ctx, st.Workflow)
	case stepPause:
		return took, s.set(ctx, id, module.CopySourcePaused, zero, false)
	case stepDelete:
		if err := s.set(ctx, id, module.CopySourceGone, zero, false); err != nil {
			return took, err
		}
		return took, s.p.Store.EndCopy(ctx, id)
	case stepDrop:
		dropped, err := s.drop(ctx, st.Workflow)
		if !dropped {
			return stepNone, err
		}
		return took, err
	}
	return stepNone, nil
}

// source is what the webhook, command, rule or task of id is.
func (s *Service) source(ctx context.Context, id uuid.UUID) (module.CopySource, error) {
	src, err := s.p.Webhooks.CopySource(ctx, id)
	if err != nil || src != module.CopySourceGone || s.p.Rules == nil {
		return src, err
	}
	return s.p.Rules.CopySource(ctx, id)
}

// running is the state of the copy st, but a copy enabled for an owner who
// may no longer sign in is off: it pauses at its next run (ownerLost),
// and its source fires nothing for them meanwhile.
func (s *Service) running(ctx context.Context, st workflows.CopyState) (copyState, error) {
	c, w := stateOf(st), st.Workflow
	if c != copyOn || w.Workspace() {
		return c, nil
	}
	_, err := s.p.Accounts.PrincipalOf(ctx, w.OwnerID, zero)
	switch {
	case w.OwnerID == zero || refused(err):
		return copyOff, nil
	case err != nil:
		return c, err
	}
	return c, nil
}

// activate makes the source of w active: a webhook as the workflow's
// owner, reaching internal hosts only while the workflow may.
func (s *Service) activate(ctx context.Context, w workflows.Workflow) error {
	may, err := s.mayReachInternal(ctx, w.ID)
	if err != nil {
		return err
	}
	return s.set(ctx, w.ID, module.CopySourceActive, w.OwnerID, may)
}

// mayReachInternal asks the workflows service (PrivilegedNow); without
// one, nothing may.
func (s *Service) mayReachInternal(ctx context.Context, id uuid.UUID) (bool, error) {
	p := s.privileges.Load()
	if p == nil {
		return false, nil
	}
	return (*p).PrivilegedNow(ctx, id)
}

// Privileges says whether a workflow may reach hosts admins listed as
// internal; the workflows service answers it.
type Privileges interface {
	PrivilegedNow(ctx context.Context, id uuid.UUID) (bool, error)
}

// UsePrivileges sets who says it, once that service is built: it is built
// on the store that uses this copy (Retiring).
func (s *Service) UsePrivileges(p Privileges) { s.privileges.Store(&p) }

// set makes the source of id to; the module that holds none of it
// changes nothing.
func (s *Service) set(ctx context.Context, id uuid.UUID, to module.CopySource, by uuid.UUID, mayReachInternal bool) error {
	err := s.p.Webhooks.SetCopySource(ctx, id, to, by, mayReachInternal)
	if s.p.Rules != nil {
		err = errors.Join(err, s.p.Rules.SetCopySource(ctx, id, to))
	}
	return err
}

// drop deletes a held copy that never ran and whose source went, so nobody
// enables what its source's person deleted, and forgets it: its source is
// gone already. Its lists hear of it. One that ran stays for a person to
// delete, as its runs may be held.
func (s *Service) drop(ctx context.Context, w workflows.Workflow) (bool, error) {
	ev := workflows.Event{WorkflowID: w.ID, ChannelID: w.ChannelID, Commands: w.Command() != ""}
	dropped, err := s.p.Store.DropHeldCopy(ctx, w.ID, ev)
	if err != nil || !dropped {
		return false, err
	}
	return true, s.p.Store.EndCopy(ctx, w.ID)
}

// reconcile follows every copy, deleted ones too, and every copied
// source, paused or not, and returns how many it changed.
func (s *Service) reconcile(ctx context.Context) (int, error) {
	changed := 0
	one := func(ctx context.Context, id uuid.UUID) error {
		return s.p.Store.InCopy(ctx, id, func(ctx context.Context) error {
			took, err := s.follow(ctx, id)
			if took != stepNone && err == nil {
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
