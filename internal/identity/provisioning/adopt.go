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
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// Adopt hands an existing person's account to a provider's provisioning
// under its id for them (externalID), with a link to the provider of that
// subject, so the provider's create of the address finds it instead of a
// conflict. Only admins may, from a fresh browser session: no account is ever
// linked by its address alone. An admin's or a compliance account is never
// adopted (refusePrivileged), as no admin recovers one: whoever holds the
// subject at the provider signs in as the account. A new link is announced
// to the person. It takes the account's lock under the written order, as a
// sign-on claiming an account does.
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
	var done adoption
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		done, err = s.adopt(ctx, tx, provider, userID, a)
		return err
	})
	if err != nil {
		return Provisioned{}, err
	}
	s.kernel.Record(ctx, p, audit.ScimAccountAdopted, identity.UserTarget(userID), map[string]string{"provider": providerID.String()})
	if done.previous != "" {
		s.kernel.Record(ctx, p, audit.ScimUserRelinked, identity.UserTarget(userID), map[string]string{"previous": done.previous, "externalId": a})
		s.kernel.SessionsEnded(ctx, userID)
	}
	if done.linked != nil {
		s.kernel.Unsent(ctx, p, *done.linked)
	}
	return s.provisioned(ctx, s.store, c, userID)
}

// adoption is what an adoption did: the provider's id it replaced, empty
// without one, and the notice of a new link, nil without one.
type adoption struct {
	previous string
	linked   *identity.Notice
}

// adopt is Adopt in tx.
func (s *Service) adopt(ctx context.Context, tx Store, provider signon.SignOnProvider, userID uuid.UUID, external string) (adoption, error) {
	if err := refuseEmergency(ctx, tx, userID); err != nil {
		return adoption{}, err
	}
	if _, _, err := waysin.Of(ctx, tx, userID); err != nil {
		return adoption{}, err
	}
	u, err := tx.UserByID(ctx, userID)
	if err != nil {
		return adoption{}, err
	}
	if u.Kind != identity.KindPerson {
		return adoption{}, identity.ErrNotFound
	}
	if err := refusePrivileged(u, "userId"); err != nil {
		return adoption{}, err
	}
	now := s.kernel.Now()
	var done adoption
	if done.previous, err = s.adoptable(ctx, tx, u, provider.ID, external, now); err != nil {
		return adoption{}, err
	}
	if done.linked, err = s.linkOnce(ctx, tx, u, provider, external); err != nil {
		return adoption{}, err
	}
	m := identity.Managed{UserID: userID, ProviderID: provider.ID, ExternalID: external, CreatedAt: now, UpdatedAt: now}
	if err := taken(tx.InsertManagedAccount(ctx, m)); err != nil {
		return adoption{}, err
	}
	return done, tx.Emit(ctx, identity.ProfileEvent(userID))
}

// adoptable refuses an account another provider manages. One its
// provider removed is released for the new one; one the same provider
// manages is adopted again under the new id: a new id ends the access
// the old one gave, as relink does, and adoptable returns the old id for
// the audit.
func (s *Service) adoptable(ctx context.Context, tx Store, u identity.User, providerID uuid.UUID, external string, now time.Time) (string, error) {
	m, err := tx.ManagedAccount(ctx, u.ID)
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return "", nil
	case err != nil:
		return "", err
	case m.RemovedAt == nil && m.ProviderID != providerID:
		return "", fmt.Errorf("%w: userId: another identity provider manages the account", identity.ErrConflict)
	}
	if m.RemovedAt != nil {
		if err := s.leaveGroups(ctx, m); err != nil {
			return "", err
		}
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

// linkOnce links the account to the provider's subject unless it is, and
// returns the notice of a new link.
func (s *Service) linkOnce(ctx context.Context, tx Store, u identity.User, p signon.SignOnProvider, subject string) (*identity.Notice, error) {
	l, err := tx.SignOnLinkBySubject(ctx, p.ID, subject)
	switch {
	case err == nil && l.UserID == u.ID:
		return nil, nil
	case err == nil:
		return nil, fmt.Errorf("%w: externalId: another account is linked to it", identity.ErrConflict)
	case !errors.Is(err, identity.ErrNotFound):
		return nil, fmt.Errorf("look up the link: %w", err)
	}
	return s.link(ctx, tx, u.ID, p, subject)
}

// link links the account to the provider's subject, a new way in, and
// writes the person a notice of it, which it returns for Kernel.Unsent.
func (s *Service) link(ctx context.Context, tx Store, userID uuid.UUID, p signon.SignOnProvider, subject string) (*identity.Notice, error) {
	link := identity.SignOnLink{ID: uuid.New(), UserID: userID, ProviderID: p.ID, Issuer: p.Issuer, Subject: subject, CreatedAt: s.kernel.Now()}
	if err := taken(tx.InsertSignOnLink(ctx, link)); err != nil {
		return nil, err
	}
	notice := identity.Notice{UserID: userID, Kind: identity.NoticeSignOnLinked, Name: p.Name}
	return &notice, s.kernel.Notify(ctx, tx, notice)
}
