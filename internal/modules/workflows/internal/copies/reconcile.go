// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies

import (
	"context"
	"errors"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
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
// nothing, and the next round copies the source again as it is then. A
// copy stored is audited with its source (incoming, outgoing, command,
// eventRule, recurringTask), by no one: the upgrade created it, and an
// admin who finds a new workflow sees where it came from.
func (s *Service) settle(ctx context.Context, c workflows.Copy, source string, mark func(context.Context) error) error {
	id, added := c.Workflow.ID, false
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
		if added, err = s.insert(ctx, c); err != nil {
			return err
		}
		_, err = s.follow(ctx, id)
		return err
	})
	if errors.Is(err, module.ErrCopySourceGone) {
		return nil // deleted since it was listed: nothing to copy
	}
	if err == nil && added {
		s.record(ctx, c.Workflow, source)
	}
	return err
}

// record audits a stored copy by identifiers only, as the workflows
// service audits a workflow created.
func (s *Service) record(ctx context.Context, w workflows.Workflow, source string) {
	details := map[string]string{"source": source, "scope": string(w.Scope), "version": strconv.Itoa(w.Version)}
	if w.ChannelID != zero {
		details["channelId"] = w.ChannelID.String()
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowCreated, Target: "workflows/" + w.ID.String(), Outcome: audit.OutcomeSuccess, Details: details,
	})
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
	src, webhook, err := s.source(ctx, id)
	if err != nil {
		return stepNone, err
	}
	c, err := s.running(ctx, st, webhook)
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

// source is what the webhook, command, rule or task of id is; webhook
// when it is the integrations module's (a webhook or a command).
func (s *Service) source(ctx context.Context, id uuid.UUID) (src module.CopySource, webhook bool, err error) {
	src, err = s.p.Webhooks.CopySource(ctx, id)
	if err != nil || src != module.CopySourceGone {
		return src, err == nil, err
	}
	if s.p.Rules == nil {
		return src, false, nil
	}
	src, err = s.p.Rules.CopySource(ctx, id)
	return src, false, err
}

// running is the state of the copy st, but a copy enabled for an owner who
// may no longer sign in, or no longer reach its channel, is off: it pauses
// at its next run (ownerLost), as runs.actor decides, and its source fires
// nothing for them meanwhile. So is a webhook's copy whose owner, no admin,
// reads its public channel as no member: the integrations module pauses a
// webhook whose creator is no member, and a resume here would undo it each
// round. A rule's source keeps firing as its workflow does.
func (s *Service) running(ctx context.Context, st workflows.CopyState, webhook bool) (copyState, error) {
	c, w := stateOf(st), st.Workflow
	if c != copyOn || w.Workspace() {
		return c, nil
	}
	p, err := s.p.Accounts.PrincipalOf(ctx, w.OwnerID, zero)
	if err == nil && !w.Personal() && s.p.Channels != nil {
		var ch chat.ChannelView
		ch, err = s.p.Channels.Channel(identity.WithPrincipal(ctx, p), w.ChannelID)
		if err == nil && (ch.Kind == chat.KindDirect || ch.Encrypted || webhook && ch.Role == "" && p.Role != identity.RoleAdmin) {
			return copyOff, nil
		}
	}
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
