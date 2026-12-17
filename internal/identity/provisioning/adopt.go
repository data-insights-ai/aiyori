// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provisioning

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// Adopt hands an existing person's account to a provider's provisioning
// under its id for them (externalID), with a link to the provider of that
// subject, so the provider's create of the address finds it instead of a
// conflict. Only admins may, from a fresh browser session: no account is ever
// linked by its address alone. It takes the account's lock under the
// written order, as a sign-on claiming an account does.
func (s *Service) Adopt(ctx context.Context, providerID, userID uuid.UUID, externalID string) (Provisioned, error) {
	p, err := s.kernel.RequireFreshAdminSession(ctx)
	if err != nil {
		return Provisioned{}, err
	}
	c, err := s.connectionOf(ctx, providerID)
	if err != nil {
		return Provisioned{}, err
	}
	provider, err := s.store.SignOnProvider(ctx, providerID)
	if err != nil {
		return Provisioned{}, err
	}
	a, err := normalizeExternal(externalID)
	if err != nil {
		return Provisioned{}, err
	}
	now := s.kernel.Now()
	var previous string
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := refuseEmergency(ctx, tx, userID); err != nil {
			return err
		}
		if _, _, err := waysin.Of(ctx, tx, userID); err != nil {
			return err
		}
		u, err := tx.UserByID(ctx, userID)
		if err != nil {
			return err
		}
		if u.Kind != identity.KindPerson {
			return identity.ErrNotFound
		}
		if previous, err = adoptable(ctx, tx, u, providerID, a, now); err != nil {
			return err
		}
		if err := linkOnce(ctx, tx, userID, providerID, provider.Issuer, a, now); err != nil {
			return err
		}
		m := identity.Managed{UserID: userID, ProviderID: providerID, ExternalID: a, CreatedAt: now, UpdatedAt: now}
		if err := taken(tx.InsertManagedAccount(ctx, m)); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.ProfileEvent(userID))
	})
	if err != nil {
		return Provisioned{}, err
	}
	s.kernel.Record(ctx, p, audit.ScimAccountAdopted, identity.UserTarget(userID), map[string]string{"provider": providerID.String()})
	if previous != "" {
		s.kernel.Record(ctx, p, audit.ScimUserRelinked, identity.UserTarget(userID), map[string]string{"previous": previous, "externalId": a})
		s.kernel.SessionsEnded(ctx, userID)
	}
	return s.provisioned(ctx, s.store, c, userID)
}

// adoptable refuses an account another provider manages. One its
// provider removed is released for the new one; one the same provider
// manages is adopted again under the new id, which is how an admin's
// link moves (relink refuses it to the provider's token): a new id ends
// the access the old one gave, as relink does, and adoptable returns the
// old id for the audit.
func adoptable(ctx context.Context, tx Store, u identity.User, providerID uuid.UUID, external string, now time.Time) (string, error) {
	m, err := tx.ManagedAccount(ctx, u.ID)
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return "", nil
	case err != nil:
		return "", err
	case m.RemovedAt == nil && m.ProviderID != providerID:
		return "", fmt.Errorf("%w: userId: another identity provider manages the account", identity.ErrConflict)
	}
	previous := ""
	if m.ProviderID == providerID && m.ExternalID != external {
		if err := leaveSubject(ctx, tx, u, m, now); err != nil {
			return "", err
		}
		previous = m.ExternalID
	}
	return previous, tx.DeleteManagedAccount(ctx, u.ID)
}

// linkOnce links the account to the provider's subject unless it is.
func linkOnce(ctx context.Context, tx Store, userID, providerID uuid.UUID, issuer, subject string, now time.Time) error {
	l, err := tx.SignOnLinkBySubject(ctx, providerID, subject)
	switch {
	case err == nil && l.UserID == userID:
		return nil
	case err == nil:
		return fmt.Errorf("%w: externalId: another account is linked to it", identity.ErrConflict)
	case !errors.Is(err, identity.ErrNotFound):
		return fmt.Errorf("look up the link: %w", err)
	}
	link := identity.SignOnLink{ID: uuid.New(), UserID: userID, ProviderID: providerID, Issuer: issuer, Subject: subject, CreatedAt: now}
	return taken(tx.InsertSignOnLink(ctx, link))
}
