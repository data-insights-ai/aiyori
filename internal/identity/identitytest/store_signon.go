// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// The store implements single sign-on's port.
var _ signon.Store = (*Store)(nil)

// signOnData are the providers, links and rules of single sign-on.
type signOnData struct {
	providers map[uuid.UUID]signon.SignOnProvider
	links     map[uuid.UUID]identity.SignOnLink
	rules     identity.SignOnRules
}

func newSignOnData() signOnData {
	return signOnData{providers: map[uuid.UUID]signon.SignOnProvider{}, links: map[uuid.UUID]identity.SignOnLink{}}
}

func (d signOnData) clone() signOnData {
	return signOnData{providers: maps.Clone(d.providers), links: maps.Clone(d.links), rules: d.rules}
}

// SignOnProviders implements identity.Store.
func (s *Store) SignOnProviders(context.Context) ([]signon.SignOnProvider, error) {
	defer s.lock()()
	out := slices.Collect(maps.Values(s.data.signOn.providers))
	slices.SortFunc(out, func(a, b signon.SignOnProvider) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// SignOnProvider implements identity.Store.
func (s *Store) SignOnProvider(_ context.Context, id uuid.UUID) (signon.SignOnProvider, error) {
	defer s.lock()()
	p, ok := s.data.signOn.providers[id]
	if !ok {
		return signon.SignOnProvider{}, identity.ErrNotFound
	}
	return p, nil
}

// InsertSignOnProvider implements identity.Store, with the database's one
// provider per issuer and client.
func (s *Store) InsertSignOnProvider(_ context.Context, p signon.SignOnProvider) error {
	defer s.lock()()
	if err := schemaRefuses(p); err != nil {
		return err
	}
	if s.clashes(p) {
		return identity.ErrConflict
	}
	s.data.signOn.providers[p.ID] = p
	return nil
}

// errProviderRefused is what the fake answers for a provider the schema
// refuses (sign_on_providers_issuer_check, sign_on_providers_saml).
var errProviderRefused = errors.New("identitytest: the schema refuses the provider")

// schemaRefuses checks p as the schema does: an https issuer, or a saml
// provider's URI or none, and a saml provider's own key and certificate.
func schemaRefuses(p signon.SignOnProvider) error {
	saml := p.Kind == signon.KindSAML
	issuerOK := strings.HasPrefix(p.Issuer, "https://") || saml && (p.Issuer == "" || strings.Contains(p.Issuer, ":"))
	samlOK := saml == (p.SAML != nil) && (!saml || len(p.SAML.SealedKey) > 0 && len(p.SAML.Certificate) > 0)
	if !issuerOK || !samlOK {
		return errProviderRefused
	}
	return nil
}

func (s *Store) clashes(p signon.SignOnProvider) bool {
	for _, other := range s.data.signOn.providers {
		if other.ID != p.ID && other.Issuer == p.Issuer && other.ClientID == p.ClientID {
			return true
		}
	}
	return false
}

// UpdateSignOnProvider implements identity.Store.
func (s *Store) UpdateSignOnProvider(_ context.Context, p signon.SignOnProvider, readAt time.Time) error {
	defer s.lock()()
	was, ok := s.data.signOn.providers[p.ID]
	if !ok {
		return identity.ErrNotFound
	}
	if err := schemaRefuses(p); err != nil {
		return err
	}
	if !was.UpdatedAt.Equal(readAt) || s.clashes(p) {
		return identity.ErrConflict
	}
	s.data.signOn.providers[p.ID] = p
	return nil
}

// UpdateSAMLMetadata implements signon.Store.
func (s *Store) UpdateSAMLMetadata(_ context.Context, p signon.SignOnProvider, readAt time.Time) (bool, error) {
	defer s.lock()()
	was, ok := s.data.signOn.providers[p.ID]
	if !ok || was.Kind != signon.KindSAML || !was.UpdatedAt.Equal(readAt) {
		return false, nil
	}
	saml := *was.SAML
	saml.SSOURL, saml.Certificates = p.SAML.SSOURL, p.SAML.Certificates
	was.SAML, was.UpdatedAt = &saml, p.UpdatedAt
	s.data.signOn.providers[p.ID] = was
	return true, nil
}

// LockSignOnIssuers implements signon.Store: the fake's lock is per call.
func (s *Store) LockSignOnIssuers(context.Context) error { return nil }

// SignOnProvidersOfIssuer implements signon.Store.
func (s *Store) SignOnProvidersOfIssuer(_ context.Context, issuer string) ([]signon.SignOnProvider, error) {
	defer s.lock()()
	var out []signon.SignOnProvider
	for _, p := range s.data.signOn.providers {
		if p.Issuer == issuer {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b signon.SignOnProvider) int { return a.ID.Compare(b.ID) })
	return out, nil
}

// DeleteSignOnLinksOfProvider implements signon.Store.
func (s *Store) DeleteSignOnLinksOfProvider(_ context.Context, providerID uuid.UUID) (int, error) {
	defer s.lock()()
	n := 0
	for id, l := range s.data.signOn.links {
		if l.ProviderID == providerID {
			delete(s.data.signOn.links, id)
			n++
		}
	}
	return n, nil
}

// DeleteSignOnProvider implements identity.Store.
func (s *Store) DeleteSignOnProvider(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	if _, ok := s.data.signOn.providers[id]; !ok {
		return identity.ErrNotFound
	}
	delete(s.data.signOn.providers, id)
	maps.DeleteFunc(s.data.provisioning, func(_ uuid.UUID, a identity.ProvisioningAccount) bool { return a.ProviderID == id })
	maps.DeleteFunc(s.data.managed, func(_ uuid.UUID, m identity.Managed) bool { return m.ProviderID == id })
	for sid, session := range s.data.sessions {
		if session.SignOnProvider != nil && *session.SignOnProvider == id {
			session.SignOnProvider = nil // ON DELETE SET NULL
			s.data.sessions[sid] = session
		}
	}
	return nil
}

// InsertSignOnLink implements identity.Store.
func (s *Store) InsertSignOnLink(_ context.Context, l identity.SignOnLink) error {
	defer s.lock()()
	for _, other := range s.data.signOn.links {
		if other.Subject == l.Subject && other.ProviderID == l.ProviderID {
			return identity.ErrSignOnTaken
		}
	}
	s.data.signOn.links[l.ID] = l
	return nil
}

// SignOnLinkBySubject implements identity.Store.
func (s *Store) SignOnLinkBySubject(_ context.Context, providerID uuid.UUID, subject string) (identity.SignOnLink, error) {
	defer s.lock()()
	for _, l := range s.data.signOn.links {
		if l.ProviderID == providerID && l.Subject == subject {
			return l, nil
		}
	}
	return identity.SignOnLink{}, identity.ErrNotFound
}

// SignOnLinksOfUser implements identity.Store.
func (s *Store) SignOnLinksOfUser(_ context.Context, userID uuid.UUID) ([]identity.SignOnLink, error) {
	defer s.lock()()
	out := []identity.SignOnLink{}
	for _, l := range s.data.signOn.links {
		if l.UserID == userID {
			out = append(out, l)
		}
	}
	slices.SortFunc(out, func(a, b identity.SignOnLink) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// UsableSignOnLinksOfUser implements identity.Store.
func (s *Store) UsableSignOnLinksOfUser(ctx context.Context, userID uuid.UUID) ([]identity.SignOnLink, error) {
	links, _ := s.SignOnLinksOfUser(ctx, userID)
	defer s.lock()()
	return slices.DeleteFunc(links, func(l identity.SignOnLink) bool {
		p, ok := s.data.signOn.providers[l.ProviderID]
		return !ok || !p.Enabled()
	}), nil
}

// TouchSignOnLink implements identity.Store.
func (s *Store) TouchSignOnLink(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	l := s.data.signOn.links[id]
	l.LastUsedAt = &at
	s.data.signOn.links[id] = l
	return nil
}

// DeleteSignOnLink implements identity.Store.
func (s *Store) DeleteSignOnLink(_ context.Context, id, userID uuid.UUID) error {
	defer s.lock()()
	if l, ok := s.data.signOn.links[id]; !ok || l.UserID != userID {
		return identity.ErrNotFound
	}
	delete(s.data.signOn.links, id)
	for sid, session := range s.data.sessions {
		if session.SignOnLink != nil && *session.SignOnLink == id {
			session.SignOnLink = nil // ON DELETE SET NULL
			s.data.sessions[sid] = session
		}
	}
	return nil
}

// SignOnRules implements identity.Store.
func (s *Store) SignOnRules(context.Context) (identity.SignOnRules, error) {
	s.trace("SignOnRules")
	defer s.lock()()
	return s.data.signOn.clone().rules, nil
}

// LockSignOnProvider implements signon.Store; the fake only checks the
// provider exists.
func (s *Store) LockSignOnProvider(_ context.Context, id uuid.UUID) error {
	s.trace("LockSignOnProvider")
	defer s.lock()()
	if _, ok := s.data.signOn.providers[id]; !ok {
		return identity.ErrNotFound
	}
	return nil
}

// ShareSignOnRules implements identity.Store; the fake has one writer at
// a time anyway, so it only records the call.
func (s *Store) ShareSignOnRules(context.Context) (identity.SignOnRules, error) {
	s.trace("ShareSignOnRules")
	return s.rules(), nil
}

// LockSignOnRules implements identity.Store, as ShareSignOnRules.
func (s *Store) LockSignOnRules(context.Context) (identity.SignOnRules, error) {
	s.trace("LockSignOnRules")
	return s.rules(), nil
}

func (s *Store) rules() identity.SignOnRules {
	defer s.lock()()
	return s.data.signOn.rules
}

// UpdateSignOnRules implements identity.Store.
func (s *Store) UpdateSignOnRules(_ context.Context, r identity.SignOnRules) error {
	defer s.lock()()
	s.data.signOn.rules = r
	return nil
}

// FailEndSignOnSessions makes the next EndSignOnSessions fail with err, as
// a database that is briefly unavailable does.
func (s *Store) FailEndSignOnSessions(err error) {
	s.endSignOnFails.Store(&err)
}

// EndSignOnSessions implements identity.Store.
func (s *Store) EndSignOnSessions(_ context.Context, l signon.SignOnSessions, _ time.Time) ([]identity.Session, error) {
	defer s.lock()()
	if err := s.endSignOnFails.Swap(nil); err != nil {
		return nil, *err
	}
	var ended []identity.Session
	for id, session := range s.data.sessions {
		if session.Revoked || session.SignOnLink == nil || session.SignOnProvider == nil || *session.SignOnProvider != l.ProviderID {
			continue
		}
		link, ok := s.data.signOn.links[*session.SignOnLink]
		if !ok || link.ProviderID != l.ProviderID || l.Subject != "" && link.Subject != l.Subject || l.SIDHash != "" && session.SignOnSIDHash != l.SIDHash {
			continue
		}
		session.Revoked = true
		s.data.sessions[id] = session
		ended = append(ended, session)
	}
	return ended, nil
}

// EndLinkSessions implements identity.Store.
func (s *Store) EndLinkSessions(_ context.Context, linkID uuid.UUID, _ time.Time) ([]identity.Session, error) {
	defer s.lock()()
	var ended []identity.Session
	for id, session := range s.data.sessions {
		if !session.Revoked && session.SignOnLink != nil && *session.SignOnLink == linkID {
			session.Revoked = true
			s.data.sessions[id] = session
			ended = append(ended, session)
		}
	}
	return ended, nil
}

// EndProviderSessions implements identity.Store.
func (s *Store) EndProviderSessions(_ context.Context, providerID uuid.UUID, _ time.Time) ([]identity.Session, error) {
	defer s.lock()()
	var ended []identity.Session
	for id, session := range s.data.sessions {
		if !session.Revoked && session.SignOnProvider != nil && *session.SignOnProvider == providerID {
			session.Revoked = true
			s.data.sessions[id] = session
			ended = append(ended, session)
		}
	}
	return ended, nil
}

// CountSignOnLinksOfProvider implements signon.Store.
func (s *Store) CountSignOnLinksOfProvider(_ context.Context, providerID uuid.UUID) (int, error) {
	defer s.lock()()
	n := 0
	for _, l := range s.data.signOn.links {
		if l.ProviderID == providerID {
			n++
		}
	}
	return n, nil
}

// SignOnProviderRemoval implements signon.Store, as the query counts.
func (s *Store) SignOnProviderRemoval(_ context.Context, providerID uuid.UUID) (signon.ProviderRemoval, error) {
	defer s.lock()()
	var r signon.ProviderRemoval
	people := map[uuid.UUID]bool{}
	for _, l := range s.data.signOn.links {
		if l.ProviderID != providerID {
			continue
		}
		r.Links++
		if u := s.data.users[l.UserID]; !u.Disabled && !s.hasAnotherWayIn(u, providerID) {
			people[u.ID] = true
		}
	}
	r.PeopleWithoutWayIn = len(people)
	return r, nil
}

// hasAnotherWayIn is whether u signs in without providerID's links: by
// another enabled provider's link, or by a passkey the rules let it use.
func (s *Store) hasAnotherWayIn(u identity.User, providerID uuid.UUID) bool {
	for _, l := range s.data.signOn.links {
		if p, ok := s.data.signOn.providers[l.ProviderID]; ok && l.UserID == u.ID && l.ProviderID != providerID && p.Enabled() {
			return true
		}
	}
	for _, k := range s.data.passkeys {
		if k.UserID == u.ID && (u.Role == identity.RoleAdmin || !s.data.signOn.rules.SSOOnly) {
			return true
		}
	}
	return false
}
