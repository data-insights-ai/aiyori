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
	if !ended && !s.endedAnyway(ctx, userID) {
		return nil, err
	}
	details := map[string]string{}
	for _, k := range kept {
		details["kept."+string(k.Item)] = strconv.Itoa(k.Count)
	}
	s.record(ctx, audit.UserDeleted, userTarget(userID), details)
	if !ended {
		return nil, err
	}
	return kept, s.eraseRest(ctx, e)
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
// the parts read now; a deletion recorded already keeps its first record.
func (s *Service) beginErasure(ctx context.Context, userID uuid.UUID, visitor bool) (Erasure, error) {
	e := Erasure{UserID: userID, Visitor: visitor, Kept: map[string][]byte{}}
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
	return e, s.deps.Store.AddErasure(ctx, e, s.now())
}

// eraseIdentity ends the account and reports whether the erasure goes on.
// A refusal (the last admin, the last emergency account under "SSO only")
// or an account that is gone drops the recorded deletion, as nothing is
// left to do; any other error keeps it for the sweep, as the account may
// have ended all the same. A visitor's account is gone once its erasure
// forgot it, which is no error.
func (s *Service) eraseIdentity(ctx context.Context, e Erasure) (bool, error) {
	err := s.deps.Accounts.EraseAccount(ctx, e.UserID)
	if err == nil || !refused(err) {
		return err == nil, err
	}
	if ferr := s.deps.Store.FinishErasure(ctx, e.UserID); ferr != nil {
		return false, errors.Join(err, ferr)
	}
	if e.Visitor && errors.Is(err, identity.ErrNotFound) {
		return false, nil
	}
	return false, err
}

// refused reports whether identity answered that it does not end the
// account, as opposed to a failure on the way.
func refused(err error) bool {
	return errors.Is(err, identity.ErrInvalidInput) || errors.Is(err, identity.ErrNotFound) ||
		errors.Is(err, identity.ErrConflict) || errors.Is(err, identity.ErrForbidden)
}

// endedAnyway reports whether an erasure that failed ended the account
// before it did (its avatar's files could not be deleted, say), so the
// audit names the deletion the sweep then finishes.
func (s *Service) endedAnyway(ctx context.Context, userID uuid.UUID) bool {
	ended, err := s.deps.Accounts.Erased(ctx, userID)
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
// request can still be at it.
func (s *Service) dropAbandoned(ctx context.Context, e Erasure) error {
	if s.now().Sub(e.RequestedAt) < abandonedAfter {
		return nil
	}
	if err := s.deps.Store.FinishErasure(ctx, e.UserID); err != nil {
		return err
	}
	s.logger.WarnContext(ctx, "dropped a refused or failed account deletion; the account stays, delete it again if it should go",
		slog.String("user", e.UserID.String()), slog.Time("requested_at", e.RequestedAt))
	return nil
}
