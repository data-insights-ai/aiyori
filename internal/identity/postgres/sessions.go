// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// The store implements the invitations' port.
var _ invitations.Store = (*Store)(nil)

// The store implements the sessions' port.
var _ sessions.Store = (*Store)(nil)

// The store implements the settings' port.
var _ settings.Store = (*Store)(nil)

func toInvite(i gen.IdentityInvite) identity.Invite {
	return identity.Invite{
		ID: i.ID, Email: i.Email, Role: identity.Role(i.Role), TokenHash: i.TokenHash, CreatedBy: i.CreatedBy,
		CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, AcceptedAt: i.AcceptedAt, RevokedAt: i.RevokedAt, AdminOnly: i.AdminOnly,
		ChannelIDs: i.ChannelIds, GuestUntil: i.GuestUntil, Mailed: i.Mailed,
		MailState: identity.MailState(maybe.Value(i.MailState)), MailAttempts: int(i.MailAttempts), MailNextAt: i.MailNextAt,
	}
}

func toSession(s gen.IdentitySession) identity.Session {
	return identity.Session{
		ID: s.ID, TokenHash: s.TokenHash, UserID: s.UserID, UserAgent: s.UserAgent,
		CreatedAt: s.CreatedAt, LastSeenAt: s.LastSeenAt, ExpiresAt: s.ExpiresAt, Revoked: s.RevokedAt != nil,
		SignOnProvider: s.SignOnProviderID, SignOnLink: s.SignOnLinkID, SignOnSIDHash: maybe.Value(s.SignOnSidHash), Passkey: s.PasskeyID,
		AuthenticatedAt: s.AuthenticatedAt,
	}
}

// InsertInvite implements identity.Store.
func (s *Store) InsertInvite(ctx context.Context, i identity.Invite) error {
	err := s.q(ctx).InsertInvite(ctx, gen.InsertInviteParams{
		ID: i.ID, Email: i.Email, Role: string(i.Role), TokenHash: i.TokenHash, CreatedBy: i.CreatedBy,
		CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, AdminOnly: i.AdminOnly,
		ChannelIds: append([]uuid.UUID{}, i.ChannelIDs...), GuestUntil: i.GuestUntil, Mailed: i.Mailed,
		MailState: maybe.Of(string(i.MailState)),
	})
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" && pg.ConstraintName == "invites_pending" {
		return identity.ErrPendingInvite
	}
	return err
}

// InviteByTokenHash implements identity.Store.
func (s *Store) InviteByTokenHash(ctx context.Context, hash []byte) (identity.Invite, error) {
	i, err := s.q(ctx).InviteByTokenHash(ctx, hash)
	return toInvite(i), notFound(err)
}

// InviteByID implements identity.Store.
func (s *Store) InviteByID(ctx context.Context, id uuid.UUID) (identity.Invite, error) {
	i, err := s.q(ctx).InviteByID(ctx, id)
	return toInvite(i), notFound(err)
}

// RevokePendingInvites implements identity.Store.
func (s *Store) RevokePendingInvites(ctx context.Context, email string, at time.Time) error {
	return s.q(ctx).RevokePendingInvites(ctx, gen.RevokePendingInvitesParams{Email: email, RevokedAt: &at})
}

// RevokeExpiredInvites implements identity.Store.
func (s *Store) RevokeExpiredInvites(ctx context.Context, email string, at time.Time) error {
	return s.q(ctx).RevokeExpiredInvites(ctx, gen.RevokeExpiredInvitesParams{Email: email, RevokedAt: &at})
}

// RevokeInvitesIssuedBy implements identity.Store.
func (s *Store) RevokeInvitesIssuedBy(ctx context.Context, userID uuid.UUID, at time.Time) error {
	return s.q(ctx).RevokeInvitesIssuedBy(ctx, gen.RevokeInvitesIssuedByParams{CreatedBy: &userID, RevokedAt: &at})
}

// AcceptInvite implements identity.Store.
func (s *Store) AcceptInvite(ctx context.Context, id, userID uuid.UUID, at time.Time) error {
	rows, err := s.q(ctx).AcceptInvite(ctx, gen.AcceptInviteParams{ID: id, AcceptedAt: &at, AcceptedBy: &userID})
	return one(rows, err, identity.ErrInviteInvalid)
}

// InsertSession implements identity.Store.
func (s *Store) InsertSession(ctx context.Context, session identity.Session) error {
	return s.q(ctx).InsertSession(ctx, gen.InsertSessionParams{
		ID: session.ID, TokenHash: session.TokenHash, UserID: session.UserID, UserAgent: session.UserAgent,
		CreatedAt: session.CreatedAt, LastSeenAt: session.LastSeenAt, ExpiresAt: session.ExpiresAt,
		SignOnProviderID: session.SignOnProvider, SignOnLinkID: session.SignOnLink, SignOnSidHash: nonZero(session.SignOnSIDHash), PasskeyID: session.Passkey,
		AuthenticatedAt: session.AuthenticatedAt,
	})
}

// SessionByTokenHash implements identity.Store.
func (s *Store) SessionByTokenHash(ctx context.Context, hash []byte) (identity.Session, error) {
	session, err := s.q(ctx).SessionByTokenHash(ctx, hash)
	return toSession(session), notFound(err)
}

// TouchSession implements identity.Store.
func (s *Store) TouchSession(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.q(ctx).TouchSession(ctx, gen.TouchSessionParams{ID: id, LastSeenAt: at})
}

// SessionsOfUser implements identity.Store.
func (s *Store) SessionsOfUser(ctx context.Context, userID uuid.UUID, now, liveSince time.Time) ([]identity.Session, error) {
	rows, err := s.q(ctx).SessionsOfUser(ctx, gen.SessionsOfUserParams{UserID: userID, Now: now, LiveSince: liveSince})
	return mapAll(rows, toSession), err
}

// RevokeSession implements identity.Store.
func (s *Store) RevokeSession(ctx context.Context, id, userID uuid.UUID, at time.Time) error {
	rows, err := s.q(ctx).RevokeSession(ctx, gen.RevokeSessionParams{ID: id, UserID: userID, RevokedAt: &at})
	return one(rows, err, identity.ErrNotFound)
}

// RevokeSessionsOfUser implements identity.Store.
func (s *Store) RevokeSessionsOfUser(ctx context.Context, userID uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).RevokeSessionsOfUser(ctx, gen.RevokeSessionsOfUserParams{UserID: userID, RevokedAt: &at})
	return err
}

// EndSignOnSessions implements identity.Store.
func (s *Store) EndSignOnSessions(ctx context.Context, scope signon.SignOnSessions, at time.Time) ([]identity.Session, error) {
	rows, err := s.q(ctx).EndSignOnSessions(ctx, gen.EndSignOnSessionsParams{
		RevokedAt: &at, ProviderID: &scope.ProviderID, Subject: scope.Subject, SidHash: scope.SIDHash,
	})
	return mapAll(rows, func(r gen.EndSignOnSessionsRow) identity.Session { return ended(r.ID, r.UserID) }), err
}

// EndLinkSessions implements identity.Store.
func (s *Store) EndLinkSessions(ctx context.Context, linkID uuid.UUID, at time.Time) ([]identity.Session, error) {
	rows, err := s.q(ctx).EndLinkSessions(ctx, gen.EndLinkSessionsParams{RevokedAt: &at, LinkID: &linkID})
	return mapAll(rows, func(r gen.EndLinkSessionsRow) identity.Session { return ended(r.ID, r.UserID) }), err
}

func ended(id, userID uuid.UUID) identity.Session {
	return identity.Session{ID: id, UserID: userID, Revoked: true}
}

// SessionByID implements identity.Store.
func (s *Store) SessionByID(ctx context.Context, id uuid.UUID) (identity.Session, error) {
	session, err := s.q(ctx).SessionByID(ctx, id)
	return toSession(session), notFound(err)
}

// EndProviderSessions implements identity.Store.
func (s *Store) EndProviderSessions(ctx context.Context, providerID uuid.UUID, at time.Time) ([]identity.Session, error) {
	rows, err := s.q(ctx).EndProviderSessions(ctx, gen.EndProviderSessionsParams{RevokedAt: &at, ProviderID: &providerID})
	return mapAll(rows, func(r gen.EndProviderSessionsRow) identity.Session { return ended(r.ID, r.UserID) }), err
}

// EndPasskeySessions implements passkeys.Store.
func (s *Store) EndPasskeySessions(ctx context.Context, passkeyID uuid.UUID, at time.Time) ([]identity.Session, error) {
	rows, err := s.q(ctx).EndPasskeySessions(ctx, gen.EndPasskeySessionsParams{RevokedAt: &at, PasskeyID: &passkeyID})
	return mapAll(rows, func(r gen.EndPasskeySessionsRow) identity.Session { return ended(r.ID, r.UserID) }), err
}
