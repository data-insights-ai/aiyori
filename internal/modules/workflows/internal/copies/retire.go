// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Rollback widens nothing (ADR 0037): a copy that stops or goes pauses
// or deletes its source, which only the release before reads. Each path
// that stops one does so at once (Retiring); the copy's round settles
// what that missed (reconcile).

// settle stores c, held back while it is to run, marks its source with
// mark (only as the copy read it), then lets it run: until the source is marked only the source
// fires, never both. One stopped in between is let run by the next
// round (reconcile).
func (s *Service) settle(ctx context.Context, c workflows.Copy, mark func(context.Context) error) error {
	run := c.Workflow.Enabled
	if run {
		c.Workflow.Enabled, c.Workflow.PausedReason = false, workflows.ErrorCopying
	}
	added, err := s.insert(ctx, c)
	if err != nil {
		return err
	}
	// A copy an earlier round made whose source changed before it was
	// marked takes the source as it is now.
	if !added {
		if err := s.p.Store.RefreshCopy(ctx, c); err != nil {
			return err
		}
	}
	if err := mark(ctx); errors.Is(err, module.ErrCopySourceGone) {
		return s.drop(ctx, c.Workflow.ID)
	} else if err != nil {
		return err
	}
	if err := s.p.Store.MarkCopySource(ctx, c.Workflow.ID); err != nil {
		return err
	}
	if !run {
		return nil
	}
	return s.release(ctx, c.Workflow)
}

// release lets a held copy run, its owner checked again as the copy
// checked it: one who left, was erased or may no longer sign in
// meanwhile gets it paused as ownerLost.
func (s *Service) release(ctx context.Context, w workflows.Workflow) error {
	reason := ""
	_, err := s.p.Accounts.PrincipalOf(ctx, w.OwnerID, zero)
	switch {
	case w.Workspace():
		return s.p.Store.SettleCopy(ctx, w.ID, "") // no owner: its account acts, as the command's did
	case w.OwnerID == zero || refused(err):
		reason = workflows.ErrorOwnerLost
	case err != nil:
		return err
	}
	return s.p.Store.SettleCopy(ctx, w.ID, reason)
}

// Retire pauses the source of a copied workflow that stopped, or deletes
// it when the workflow went; a workflow that is no copy has none.
func (s *Service) Retire(ctx context.Context, id uuid.UUID, deleted bool) error {
	err := s.p.Webhooks.RetireCopy(ctx, id, deleted)
	if s.p.Rules != nil {
		err = errors.Join(err, s.p.Rules.RetireCopy(ctx, id, deleted))
	}
	return err
}

// Resume undoes Retire for a copied workflow enabled again as it was
// copied (CopyLimits: no person wrote a version of it): its webhook or
// rule runs again and its command is a command again, with what the
// source held, so a rollback after it keeps it working. A workflow a
// person changed leaves its source retired: the release before would run
// what no longer matches it. A resumed webhook is by's, who enabled it,
// never its creator's again, who may have lost access. A task Retire
// deleted stays gone.
func (s *Service) Resume(ctx context.Context, w workflows.Workflow, by uuid.UUID) error {
	if !w.CopyLimits {
		return nil
	}
	err := s.p.Webhooks.ResumeCopy(ctx, w.ID, by)
	if s.p.Rules != nil {
		err = errors.Join(err, s.p.Rules.ResumeCopy(ctx, w.ID))
	}
	return err
}

// reconcile settles each copied source that would fire after a rollback
// with its workflow: one held back runs now that its source is marked,
// one disabled pauses its source, one gone deletes it. It returns how
// many it changed.
func (s *Service) reconcile(ctx context.Context) (int, error) {
	changed := 0
	settle := func(ctx context.Context, id uuid.UUID) error {
		w, err := s.p.Store.Workflow(ctx, id)
		if err == nil {
			// Its source is marked: the sweep below leaves a person's copy
			// of a recurring task, whose task retiring deletes.
			err = s.p.Store.MarkCopySource(ctx, id)
		}
		switch {
		case errors.Is(err, workflows.ErrNotFound):
			err = s.Retire(ctx, id, true)
		case err != nil:
			return err
		case w.PausedReason == workflows.ErrorCopying:
			err = s.release(ctx, w)
		case !w.Enabled:
			err = s.Retire(ctx, id, false)
		default:
			return nil
		}
		if err == nil {
			changed++
		}
		return err
	}
	self := func(id uuid.UUID) uuid.UUID { return id }
	_, err := each(ctx, "copied webhook", s.p.Webhooks.ActiveCopies, self, settle)
	if s.p.Rules != nil {
		_, rulesErr := each(ctx, "copied rule or task", s.p.Rules.ActiveCopies, self, settle)
		err = errors.Join(err, rulesErr)
	}
	heldID := func(h workflows.HeldCopy) uuid.UUID { return h.ID }
	_, droppedErr := each(ctx, "held copy", s.p.Store.HeldCopies, heldID, func(ctx context.Context, h workflows.HeldCopy) error {
		dropped, err := s.orphan(ctx, h)
		if dropped {
			changed++
		}
		return err
	})
	err = errors.Join(err, droppedErr)
	return changed, err
}

// Retiring is the workflows store on which disabling or deleting a
// workflow, by a person, the engine or an erasure, retires its copied
// source at once (Retire). A source it could not retire is logged and
// left to the copy's round.
type Retiring struct {
	workflows.Store
	Copies *Service
	Logger *slog.Logger
}

var _ workflows.Store = Retiring{}

// Update implements workflows.Store.
func (r Retiring) Update(ctx context.Context, w, read workflows.Workflow, newVersion bool, by uuid.UUID, ev workflows.Event) error {
	if err := r.Store.Update(ctx, w, read, newVersion, by, ev); err != nil {
		return err
	}
	// One stopped while held back for its copy (ErrorCopying) retires its
	// source too, marked copied or not, so it never comes back.
	if !w.Enabled && w.PausedReason != workflows.ErrorCopying && (read.Enabled || read.PausedReason == workflows.ErrorCopying) {
		r.retire(ctx, w.ID, false)
	}
	// One enabled again by a person runs its source again for a rollback.
	if w.Enabled && !read.Enabled && read.PausedReason != workflows.ErrorCopying {
		r.resume(ctx, w, by)
	}
	return nil
}

// Delete implements workflows.Store.
func (r Retiring) Delete(ctx context.Context, id uuid.UUID, held workflows.Holds, ev workflows.Event) error {
	if err := r.Store.Delete(ctx, id, held, ev); err != nil {
		return err
	}
	r.retire(ctx, id, true)
	return nil
}

// ErasePerson implements workflows.Store.
func (r Retiring) ErasePerson(
	ctx context.Context, userID uuid.UUID, at time.Time, held workflows.Holds,
) (paused, deleted []workflows.Workflow, err error) {
	paused, deleted, err = r.Store.ErasePerson(ctx, userID, at, held)
	if err != nil {
		return paused, deleted, err
	}
	for _, w := range paused {
		r.retire(ctx, w.ID, false)
	}
	for _, w := range deleted {
		r.retire(ctx, w.ID, true)
	}
	return paused, deleted, nil
}

func (r Retiring) retire(ctx context.Context, id uuid.UUID, deleted bool) {
	if err := r.Copies.Retire(ctx, id, deleted); err != nil {
		r.Logger.LogAttrs(ctx, slog.LevelError, "workflows copies: retire the source", slog.String("workflowId", id.String()), slog.Any("error", err))
	}
}

func (r Retiring) resume(ctx context.Context, w workflows.Workflow, by uuid.UUID) {
	if err := r.Copies.Resume(ctx, w, by); err != nil {
		r.Logger.LogAttrs(ctx, slog.LevelError, "workflows copies: resume the source", slog.String("workflowId", w.ID.String()), slog.Any("error", err))
	}
}

// drop deletes a copy whose source was deleted before it was marked, held
// to run or paused as its source was (ownerLost, review), so nobody
// enables what its source's person deleted. The store keeps one a person
// enabled, disabled or wrote a version of meanwhile (DropHeldCopy). Its
// lists hear of it, a person's Waiting for you too.
func (s *Service) drop(ctx context.Context, id uuid.UUID) error {
	w, err := s.p.Store.Workflow(ctx, id)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	ev := workflows.Event{WorkflowID: id, ChannelID: w.ChannelID, Commands: w.Command() != "", Review: w.PausedReason == workflows.ErrorReview}
	if w.Personal() {
		ev.ChannelID, ev.PersonID = uuid.UUID{}, w.OwnerID
	}
	return s.p.Store.DropHeldCopy(ctx, id, ev)
}

// orphan drops a held copy whose source went, which no round lists
// again: one whose mark failed (it changed, then went before the next
// round), or a paused one whose webhook or rule was deleted after a
// rollback. A recurring task the copy retired once marked is deleted by
// that retire, so a marked copy of one (a person's own) stays.
func (s *Service) orphan(ctx context.Context, h workflows.HeldCopy) (bool, error) {
	w, err := s.p.Store.Workflow(ctx, h.ID)
	if err != nil {
		return false, ignoreGone(err)
	}
	there := true
	switch {
	case !fromAssistant(w.Definition):
		there, err = s.p.Webhooks.CopySourceThere(ctx, h.ID)
	case s.p.Rules == nil, h.SourceMarked && w.Personal():
	default:
		there, err = s.p.Rules.CopySourceThere(ctx, h.ID, !h.SourceMarked)
	}
	if err != nil || there {
		return false, err
	}
	return true, s.drop(ctx, h.ID)
}

// fromAssistant reports whether def is the copy of an event rule or a
// recurring task (an agent or a remind step, definitions.go), not of a
// webhook or command, so the module that holds its source is asked.
func fromAssistant(def []byte) bool {
	var d struct {
		Steps []struct {
			Kind string `json:"kind"`
		} `json:"steps"`
	}
	if json.Unmarshal(def, &d) != nil {
		return false
	}
	return slices.ContainsFunc(d.Steps, func(s struct {
		Kind string `json:"kind"`
	}) bool {
		return s.Kind == "agent" || s.Kind == "remind"
	})
}

// ignoreGone: a workflow gone meanwhile needs nothing more.
func ignoreGone(err error) error {
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	return err
}
