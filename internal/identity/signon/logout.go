// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// SignOnLogout is a provider's verified back-channel logout (OpenID Connect
// Back-Channel Logout 1.0): the issuer, and its subject and/or provider
// session (sid).
type SignOnLogout struct {
	Issuer  string
	Subject string
	SID     string
}

// SignOnSessions are the sessions a logout ends: those the provider
// ProviderID started through its links of Subject; with SIDHash only
// those of that provider session, and with SIDHash alone those of any of
// its links. Other providers' sessions stay, even for the same issuer. An
// empty Subject or SIDHash matches any.
type SignOnSessions struct {
	ProviderID uuid.UUID
	Subject    string
	SIDHash    string
}

// The back-channel logout's limits: before verification per client
// address, whatever provider the path names, so a flood of forged tokens
// from one address does not shut out the providers' own; after it per
// provider, spent only by tokens that verified (WithLogoutLimits); and the
// warnings of a provider whose keys cannot be fetched, per provider
// (WithLogger).
const (
	logoutAddressKey  = "sign-on-logout-address:"
	logoutProviderKey = "sign-on-logout:"
	keyWarningKey     = "sign-on-logout-keys-warning:"
)

// SignOnLogoutURL is the back-channel logout URI admins register at a
// provider, one per provider as the redirect URI is.
func (s *Service) SignOnLogoutURL(providerID uuid.UUID) string {
	return s.kernel.Settings().PublicURL.JoinPath("/api/v1/sign-on/providers", url.PathEscape(providerID.String()), "logout").String()
}

// LogoutByProvider ends the sessions a provider's back-channel logout token
// names. It needs no caller: the token, signed by the provider and used
// once, is the credential. Calls are limited per client address before
// the token is checked, and per provider after; every
// verified token, and every one refused as invalid, replayed or over the
// provider's budget, is audited.
func (s *Service) LogoutByProvider(ctx context.Context, providerID uuid.UUID, token string) error {
	if s.flow == nil {
		return identity.ErrNotFound
	}
	address := identity.ClientKey(ctx)
	if err := identity.Allow(ctx, s.logoutsPerAddress, logoutAddressKey+address); err != nil {
		return err
	}
	p, err := s.store.SignOnProvider(ctx, providerID)
	if err != nil {
		return err
	}
	if p.Kind == KindSAML {
		return identity.ErrNotFound // no single logout
	}
	// The sessions end inside admit: should that fail, the token's jti is
	// forgotten again and the provider's retry is heard, not refused as a
	// replay while the sessions live on.
	var ended []identity.Session
	endSessions := func(ctx context.Context, logout SignOnLogout) error {
		if err := identity.Allow(ctx, s.logoutsPerProvider, logoutProviderKey+providerID.String()); err != nil {
			return err
		}
		return identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
			var err error
			ended, err = tx.EndSignOnSessions(ctx, SignOnSessions{
				ProviderID: providerID, Subject: logout.Subject, SIDHash: identity.SIDHash(logout.SID),
			}, s.now())
			if err != nil {
				return fmt.Errorf("end the sessions: %w", err)
			}
			return identity.EmitSessionsEnded(ctx, tx, usersOf(ended)...)
		})
	}
	err = s.flow.VerifyLogout(ctx, SignOnClient{ProviderID: p.ID, Issuer: p.Issuer, ClientID: p.ClientID}, token, endSessions)
	if err != nil {
		if reason := logoutReason(err); reason != "" {
			s.kernel.Audit(ctx, audit.Entry{
				Action: audit.SignOnLoggedOut, Target: providerTarget(providerID), Outcome: audit.OutcomeFailure,
				Details: map[string]string{"reason": reason},
			})
		}
		s.logKeysUnfetched(ctx, providerID, err)
		return err
	}
	users := usersOf(ended)
	s.kernel.Audit(ctx, audit.Entry{Action: audit.SignOnLoggedOut, Target: providerTarget(providerID), Details: map[string]string{
		"count": strconv.Itoa(len(ended)), "sessions": identity.SessionIDs(ended), "users": identity.JoinIDs(users),
	}})
	for _, user := range users {
		s.kernel.SessionsEnded(ctx, user)
	}
	return nil
}

// logKeysUnfetched warns when a logout is answered 503 because the
// provider's keys could not be fetched (a key set URL that fails, a
// redirect the egress guard refuses, a key set too large), so an operator
// tells it from a key rotation: one of those keeps every logout of the
// provider unheard. While it lasts every logout of the provider, forged
// ones too, carries the cause, so it is warned at most once per provider
// per warnings window (WithLogger); a limiter that fails warns nothing. A
// busy answer without a cause (the keys were fetched moments ago) is how
// forged tokens are answered and is not logged, nor is one whose own
// request ended (it may have ended while waiting for another call's
// fetch, with keys that are fine). The request's context decides, not the
// cause: a key set that times out has a cause that is a deadline too. The
// cause is logged redacted, with its safe messages; no token content is
// logged.
func (s *Service) logKeysUnfetched(ctx context.Context, providerID uuid.UUID, err error) {
	busy, ok := errors.AsType[*identity.LogoutKeysBusyError](err)
	if !ok || busy.Cause == nil || s.logger == nil || ctx.Err() != nil {
		return
	}
	if identity.Allow(ctx, s.keyWarnings, keyWarningKey+providerID.String()) != nil {
		return
	}
	s.logger.WarnContext(ctx, "sign-on: a back-channel logout is answered 503, the provider's keys could not be fetched",
		slog.String("provider", providerID.String()), slog.Duration("retry_after", busy.RetryAfter),
		redact.Error(busy.Cause), redact.ErrorMessage(busy.Cause))
}

// logoutReason names why a token was refused for the audit log, and is
// empty for refusals not audited: before verification (the address limit,
// keys that could not be fetched or were fetched moments ago) a flood of
// them would fill the log.
func logoutReason(err error) string {
	switch {
	case errors.Is(err, identity.ErrLogoutInvalid):
		return "invalid"
	case errors.Is(err, identity.ErrLogoutReplayed):
		return "replayed"
	case errors.Is(err, identity.ErrRateLimited):
		return "rate_limited" // verified, over the provider's budget
	}
	return ""
}

// usersOf is the accounts of ended sessions, sorted and without repeats.
func usersOf(ended []identity.Session) []uuid.UUID {
	users := make([]uuid.UUID, len(ended))
	for i, session := range ended {
		users[i] = session.UserID
	}
	slices.SortFunc(users, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	return slices.Compact(users)
}
