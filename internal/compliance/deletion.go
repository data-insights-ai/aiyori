// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// DeleteMyAccount deletes the caller's account (GDPR Art. 17), from a
// browser session signed in within identity.FreshSession, and names what
// legal holds keep.
func (s *Service) DeleteMyAccount(ctx context.Context) ([]Kept, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	return s.DeleteAccount(ctx, p.UserID)
}

// DeleteAccount deletes a person's account: the caller's own, or another
// person's by a caller acting as admin (identity.CheckDeletion). The
// deletion is recorded before it starts, with what each part reads while
// the account still is (module.Personal.Prepare), so the sweep finishes
// one that stopped half way. Identity ends the account first, in one
// transaction; then the parts that act in the person's name, chat,
// notify and every other part remove theirs. Nothing is removed before
// identity has ended the account, so a refused deletion leaves
// everything as it was. What legal holds cover stays, and the erasure
// names it (GDPR Art. 17(3)(e)): the messages, files and reactions
// chat keeps for them, and the custodian's record a hold keeps.
func (s *Service) DeleteAccount(ctx context.Context, userID uuid.UUID) ([]Kept, error) {
	if err := s.deps.Accounts.CheckDeletion(ctx, userID); err != nil {
		return nil, err
	}
	kept, err := s.keptOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	e, err := s.beginErasure(ctx, userID, false)
	if err != nil {
		return nil, err
	}
	// Identity ends the account before any part erases (eraseRest): the
	// release of a legal hold that runs meanwhile reads identity after its
	// commit to erase a custodian the hold kept while still active
	// (holds.Service.Release).
	ended, err := s.eraseIdentity(ctx, e)
	if !ended && (refused(err) || !s.endedAnyway(ctx, userID)) {
		return nil, err
	}
	if aerr := s.auditDeletion(ctx, e, kept, false); aerr != nil || !ended {
		return nil, errors.Join(err, aerr)
	}
	return kept, s.eraseRest(ctx, e)
}

// auditDeletion records, once for each deletion that ended the account, who
// asked for it and what holds keep, with details if any. The entry commits
// with its mark, so the request and the sweep never both write it, and one
// that could not be written is the sweep's to write. The account has
// ended, so a canceled request still records it. The request names itself,
// which ended the account; the sweep (bySweep) names who asked last by the
// record as it is marked, not as it read it.
func (s *Service) auditDeletion(ctx context.Context, e Erasure, kept []Kept, bySweep bool) error {
	return s.deps.Store.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx Store) error {
		marked, first, err := tx.MarkAudited(ctx, e.UserID, s.now())
		if errors.Is(err, ErrNotFound) {
			marked, first, err = s.markAnew(ctx, tx, e)
		}
		if err != nil || !first {
			return err
		}
		details := map[string]string{}
		for _, k := range kept {
			details["kept."+string(k.Item)] = strconv.Itoa(k.Count)
		}
		by := e
		if bySweep {
			by = marked
			details["by"], details["requestedAt"] = "sweep", by.RequestedAt.UTC().Format(time.RFC3339)
		}
		s.deps.Audit.Record(ctx, audit.Entry{
			Action: audit.UserDeleted, Target: userTarget(e.UserID), Actor: by.RequestedBy, KeyID: by.RequestedKey, Details: details,
		})
		return nil
	})
}

// markAnew is MarkAudited for a deletion whose record another request
// dropped when it was refused, or finished. It records the deletion again,
// so the sweep finishes it, and asks the audit log whether it is named
// there: the record it holds keeps anyone else from naming it meanwhile.
func (s *Service) markAnew(ctx context.Context, tx Store, e Erasure) (Erasure, bool, error) {
	if err := tx.AddErasure(ctx, e, e.RequestedAt); err != nil {
		return Erasure{}, false, err
	}
	marked, first, err := tx.MarkAudited(ctx, e.UserID, s.now())
	if err != nil || !first {
		return Erasure{}, false, err
	}
	logged, err := s.deletionLogged(ctx, e.UserID)
	return marked, !logged, err
}

// auditLeft records a deletion whose request ended the account and stopped
// before it could: by whoever asked for it, marked as the sweep's entry.
func (s *Service) auditLeft(ctx context.Context, e Erasure) error {
	if e.Visitor {
		return nil
	}
	if e.RequestedBy == (uuid.UUID{}) {
		// The release before recorded neither who asked nor whether it was
		// audited; the log tells the latter.
		if logged, err := s.deletionLogged(ctx, e.UserID); err != nil || logged {
			return err
		}
	}
	kept, err := s.keptOf(ctx, e.UserID)
	if err != nil {
		return err
	}
	return s.auditDeletion(ctx, e, kept, true)
}

// deletionLogged reports whether the audit log names the account's deletion.
func (s *Service) deletionLogged(ctx context.Context, userID uuid.UUID) (bool, error) {
	about, err := s.deps.Audit.About(ctx, userID)
	if err != nil {
		return false, err
	}
	for entry, err := range about {
		if err != nil {
			return false, err
		}
		if entry.Action == audit.UserDeleted && entry.Target == userTarget(userID) {
			return true, nil
		}
	}
	return false, nil
}

// keptOf is what the holds in force keep of a person: chat's messages,
// files and reactions, then what the hold itself keeps.
func (s *Service) keptOf(ctx context.Context, userID uuid.UUID) ([]Kept, error) {
	held, err := s.deps.Hold.Held(ctx)
	if err != nil || len(held) == 0 {
		return nil, err
	}
	counts, err := s.deps.Chats.HeldOf(ctx, userID, held)
	if err != nil {
		return nil, err
	}
	custodian, err := s.deps.Hold.CustodianIn(ctx, userID)
	if err != nil {
		return nil, err
	}
	var out []Kept
	for _, k := range []Kept{{KeptMessages, counts.Messages}, {KeptFiles, counts.Files}, {KeptReactions, counts.Reactions}, {KeptCustodian, custodian}} {
		if k.Count > 0 {
			out = append(out, k)
		}
	}
	return out, nil
}

// beginErasure records a deletion before anything is removed, with what
// the parts read now and who asks for it.
func (s *Service) beginErasure(ctx context.Context, userID uuid.UUID, visitor bool) (Erasure, error) {
	e := Erasure{UserID: userID, Visitor: visitor, Kept: map[string][]byte{}, RequestedAt: s.now().Truncate(time.Microsecond)}
	if p, err := identity.PrincipalFrom(ctx); err == nil && !visitor {
		e.RequestedBy, e.RequestedKey = p.UserID, p.KeyID
	}
	for _, part := range s.deps.Parts {
		if part.Prepare == nil {
			continue
		}
		kept, err := part.Prepare(ctx, userID)
		if err != nil {
			return Erasure{}, fmt.Errorf("prepare the erasure of %s: %w", part.Module, err)
		}
		e.Kept[part.Module] = kept
	}
	if visitor {
		return e, s.deps.Store.AddErasure(ctx, e, e.RequestedAt)
	}
	return e, s.recordRequest(ctx, e)
}

// recordRequest records a person's deletion unless another request ended
// the account since this one was checked: that is no longer this one's to
// audit, and the record, or its absence, stays as the other left it.
func (s *Service) recordRequest(ctx context.Context, e Erasure) error {
	return s.deps.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.AddErasure(ctx, e, e.RequestedAt); err != nil {
			return err
		}
		ended, err := s.deps.Accounts.Erased(ctx, e.UserID)
		if err == nil && ended {
			err = identity.ErrNotFound
		}
		return err
	})
}

// eraseIdentity ends the account and reports whether the erasure goes on.
// A refusal (the last admin, the last emergency account under "SSO only")
// or an account that is gone drops the recorded deletion, as nothing is
// left to do, unless another request ended the account (dropRefused); any
// other error keeps it for the sweep, as the account may have ended all
// the same. A visitor's account is gone once its erasure forgot it, which
// is no error.
func (s *Service) eraseIdentity(ctx context.Context, e Erasure) (bool, error) {
	err := s.deps.Accounts.EraseAccount(ctx, e.UserID)
	if err == nil || !refused(err) {
		return err == nil, err
	}
	if ferr := s.dropRefused(ctx, e); ferr != nil {
		return false, errors.Join(err, ferr)
	}
	if e.Visitor && errors.Is(err, identity.ErrNotFound) {
		return false, nil
	}
	return false, err
}

// dropRefused drops the record of a refused deletion. Requests for one
// account share the record, so it stays when another one ended the account
// meanwhile: that deletion is still to be audited and finished.
func (s *Service) dropRefused(ctx context.Context, e Erasure) error {
	ctx = context.WithoutCancel(ctx)
	ended, err := s.deps.Accounts.Erased(ctx, e.UserID)
	if ended || err != nil && !errors.Is(err, identity.ErrNotFound) {
		return err
	}
	_, err = s.deps.Store.DropErasure(ctx, e.UserID, e.RequestedAt)
	return err
}

// refused reports whether identity answered that it does not end the
// account, as opposed to a failure on the way.
func refused(err error) bool {
	return errors.Is(err, identity.ErrInvalidInput) || errors.Is(err, identity.ErrNotFound) ||
		errors.Is(err, identity.ErrConflict) || errors.Is(err, identity.ErrForbidden)
}

// endedAnyway reports whether an erasure that failed ended the account
// before it did (its avatar's files could not be deleted, or the request
// was canceled, say), so the audit names the deletion the sweep then
// finishes.
func (s *Service) endedAnyway(ctx context.Context, userID uuid.UUID) bool {
	ended, err := s.deps.Accounts.Erased(context.WithoutCancel(ctx), userID)
	return err == nil && ended
}

// eraseRest removes what the core and every part keep of an erased
// account and then the record of its deletion; a visitor's erasure
// removes its traces first, while they still name it, and its chat and
// account last. Each step may run again.
func (s *Service) eraseRest(ctx context.Context, e Erasure) error {
	userID := e.UserID
	erasure := module.Erasure{Person: userID, Visitor: e.Visitor}
	if e.Visitor {
		trace, err := s.eraseTraces(ctx, e)
		if err != nil {
			return err
		}
		erasure.Trace = trace
	}
	admins, err := s.deps.Accounts.AdminIDs(ctx)
	if err != nil {
		return err
	}
	if err := s.eraseParts(ctx, e, erasure, module.StageActing); err != nil {
		return err
	}
	if err := s.deps.Chats.EraseMember(ctx, userID, admins); err != nil {
		return fmt.Errorf("erase the account's chat: %w", err)
	}
	if err := s.deps.Notifications.Erase(ctx, userID); err != nil {
		return fmt.Errorf("erase the account's notifications: %w", err)
	}
	if err := s.eraseParts(ctx, e, erasure, module.StageData); err != nil {
		return err
	}
	if e.Visitor {
		if err := s.forgetVisitor(ctx, userID); err != nil {
			return err
		}
	}
	return s.deps.Store.FinishErasure(ctx, userID)
}

// eraseParts runs the erasure of every part of the stage, in list order,
// each with what it kept when the deletion began.
func (s *Service) eraseParts(ctx context.Context, e Erasure, erasure module.Erasure, stage module.Stage) error {
	for _, part := range s.deps.Parts {
		if part.Stage != stage || part.Erase == nil {
			continue
		}
		erasure.Kept = e.Kept[part.Module]
		if err := part.Erase(ctx, erasure); err != nil {
			return fmt.Errorf("erase the account from %s: %w", part.Module, err)
		}
	}
	return nil
}

// abandonedAfter is how old the record of a deletion is before the sweep
// drops it because the account never ended: far longer than a request
// takes from recording the deletion to ending the account.
const abandonedAfter = time.Hour

// resumeErasures finishes the deletions that stopped half way: those whose
// account identity ended. A person's recorded deletion whose account still
// is was refused or failed before anything was removed, and whoever asked
// was told so: it is dropped, never carried out, so no account ends without
// someone asking for it then.
func (s *Service) resumeErasures(ctx context.Context) error {
	pending, err := s.deps.Store.PendingErasures(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range pending {
		if stands, err := s.accountStands(ctx, e); err != nil {
			errs = append(errs, err)
			continue
		} else if stands {
			errs = append(errs, s.dropAbandoned(ctx, e))
			continue
		}
		if ended, err := s.eraseIdentity(ctx, e); !ended {
			errs = append(errs, err)
			continue
		}
		// The audit names the deletion before its record goes (eraseRest).
		if err := s.auditLeft(ctx, e); err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, s.eraseRest(ctx, e))
	}
	return errors.Join(errs...)
}

// accountStands reports whether the recorded deletion of a person has not
// ended their account. A demo visitor's erasure is nobody's request: it
// goes on until the visitor is gone.
func (s *Service) accountStands(ctx context.Context, e Erasure) (bool, error) {
	if e.Visitor {
		return false, nil
	}
	ended, err := s.deps.Accounts.Erased(ctx, e.UserID)
	if errors.Is(err, identity.ErrNotFound) {
		return false, nil
	}
	return !ended, err
}

// dropAbandoned drops the record of a deletion that ended nothing, once no
// request can still be at it; one asked for anew since stays.
func (s *Service) dropAbandoned(ctx context.Context, e Erasure) error {
	if s.now().Sub(e.RequestedAt) < abandonedAfter {
		return nil
	}
	if dropped, err := s.deps.Store.DropErasure(ctx, e.UserID, e.RequestedAt); err != nil || !dropped {
		return err
	}
	s.logger.WarnContext(ctx, "dropped a refused or failed account deletion; the account stays, delete it again if it should go",
		slog.String("user", e.UserID.String()), slog.Time("requested_at", e.RequestedAt))
	return nil
}
