// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The owner's answers to a request.
const (
	DecideRequest  = "request"
	DecideStanding = "standing"
	DecideRefused  = "refused"
)

// Decide answers a request for its owner in a browser session: request
// lends the reading for OwnerRequestReading (an answer to the owner's
// message for MentionReading), standing until the grant ends and mailed
// like a key, refused leaves the tool with its own access. ErrConflict once
// decided; ErrNotFound when over or while the workspace switched reading
// for the owner off. Standing lends the owner's reading for up to a year,
// so it needs a recent sign-in like a new API key (ErrSignInAgain).
func (s *Service) Decide(ctx context.Context, id uuid.UUID, decision string) (OwnerAccessView, error) {
	require := s.kernel.RequireSession
	if decision == DecideStanding {
		require = s.kernel.RequireFreshSession
	}
	p, err := require(ctx)
	if err != nil {
		return OwnerAccessView{}, err
	}
	now := s.kernel.Now()
	a, err := s.decidable(ctx, p.UserID, id, now)
	if err != nil {
		return OwnerAccessView{}, err
	}
	key, err := s.store.APIKeyByID(ctx, a.KeyID)
	if err != nil {
		return OwnerAccessView{}, err
	}
	if key.Revoked || expired(key.ExpiresAt, now) {
		return OwnerAccessView{}, identity.ErrNotFound // the tool is disconnected
	}
	if a, err = decided(a, decision, now, key.ExpiresAt); err != nil {
		return OwnerAccessView{}, err
	}
	var notice *identity.Notice
	if decision == DecideStanding {
		c, err := s.store.OAuthClientByID(ctx, *key.ClientID)
		if err != nil {
			return OwnerAccessView{}, err
		}
		notice = &identity.Notice{UserID: a.OwnerID, Kind: identity.NoticeOwnerAccessStanding, Name: c.Name}
	}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.MoveOwnerAccess(ctx, a, identity.OwnerAccessWaiting, now.Add(-OwnerRequestLifetime)); err != nil {
			return err
		}
		if notice != nil {
			if err := s.kernel.Notify(ctx, tx, *notice); err != nil {
				return err
			}
		}
		return tx.Emit(ctx, identity.OwnerAccessEvent(a.OwnerID))
	})
	if err != nil {
		return OwnerAccessView{}, err
	}
	if notice != nil {
		s.kernel.Unsent(ctx, p, *notice)
	}
	s.kernel.Record(ctx, p, audit.OwnerAccessDecided, ownerAccessTarget(a.ID), map[string]string{
		"decision": decision, "account": key.UserID.String(), "grant": key.ID.String(),
	})
	return s.view(ctx, a)
}

// decidable is the request id waiting for owner while the workspace
// lets tools read for their owner.
func (s *Service) decidable(ctx context.Context, owner, id uuid.UUID, now time.Time) (identity.OwnerAccess, error) {
	a, err := s.store.OwnerAccessByID(ctx, id)
	if err != nil {
		return identity.OwnerAccess{}, err
	}
	if a.OwnerID != owner || expired(a.CreatedAt.Add(OwnerRequestLifetime), now) {
		return identity.OwnerAccess{}, identity.ErrNotFound
	}
	if a.State != identity.OwnerAccessWaiting {
		return identity.OwnerAccess{}, fmt.Errorf("%w: the request was decided", identity.ErrConflict)
	}
	return a, s.readingOn(ctx)
}

// EndOwnerAccess ends every delegation of a grant, for its account's owner
// or an admin in a browser session.
func (s *Service) EndOwnerAccess(ctx context.Context, accountID, keyID uuid.UUID) error {
	p, err := s.kernel.RequireSession(ctx)
	if err != nil {
		return err
	}
	key, account, _, err := s.grantOf(ctx, keyID)
	if err != nil {
		return err
	}
	switch {
	case key.UserID != accountID:
		return identity.ErrNotFound
	case *account.OwnerID != p.UserID && !p.ActsAsAdmin():
		return identity.ErrForbidden
	}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if _, err := tx.EndOwnerAccessOfKey(ctx, keyID, s.kernel.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.OwnerAccessEvent(*account.OwnerID))
	})
	if err != nil {
		return err
	}
	s.kernel.Record(ctx, p, audit.OwnerAccessDecided, identity.KeyTarget(keyID), map[string]string{"decision": "ended", "account": accountID.String()})
	return nil
}

// decided is a with the owner's decision at now: for this request (an
// hour, never past the grant's end), until the grant ends, or refused.
func decided(a identity.OwnerAccess, decision string, now, grantEnds time.Time) (identity.OwnerAccess, error) {
	switch decision {
	case DecideRequest:
		lasts := OwnerRequestReading
		if a.Kind == identity.OwnerAccessMention {
			lasts = MentionReading
		}
		a.State, a.Until = identity.OwnerAccessGranted, new(minTime(now.Add(lasts), grantEnds))
	case DecideStanding:
		a.State, a.Until = identity.OwnerAccessGranted, new(grantEnds)
	case DecideRefused:
		a.State = identity.OwnerAccessRefused
	default:
		return a, fmt.Errorf("%w: decision: request, standing or refused", identity.ErrInvalidInput)
	}
	a.DecidedAt = &now
	return a, nil
}
