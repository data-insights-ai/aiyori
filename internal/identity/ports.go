// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/httpx/v2/middleware/clientip"
	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// Store keeps the module's data. A lookup that finds nothing returns
// ErrNotFound. internal/identity/postgres implements it.
type Store interface {
	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error

	// InsertUser returns ErrConflict when another account has the address.
	InsertUser(ctx context.Context, u User) error
	UserByID(ctx context.Context, id uuid.UUID) (User, error)
	// InsertKeylessAccount marks a service account as one that never holds
	// a key (a workflow's); Keyless reports whether an account is one.
	InsertKeylessAccount(ctx context.Context, userID uuid.UUID, at time.Time) error
	Keyless(ctx context.Context, userID uuid.UUID) (bool, error)
	// UsersByIDs returns the accounts among ids, in no order.
	UsersByIDs(ctx context.Context, ids []uuid.UUID) ([]User, error)
	UserByHandle(ctx context.Context, handle []byte) (User, error)
	UserByEmail(ctx context.Context, email string) (User, error)
	ListUsers(ctx context.Context) ([]User, error)
	// EnabledWithRole returns the enabled people of a role, by id, from an
	// index: the admins whom a change is told to, on every run's path.
	EnabledWithRole(ctx context.Context, role Role) ([]uuid.UUID, error)
	// SetUserRole changes the role; ErrNotFound when the account does not exist.
	SetUserRole(ctx context.Context, id uuid.UUID, role Role) error
	// MembersAt counts, for each instant, the people whose account existed
	// and was enabled then.
	MembersAt(ctx context.Context, at []time.Time) ([]int, error)
	// SetUserDisabled disables the account at at, or enables it for nil;
	// ErrNotFound when it does not exist.
	SetUserDisabled(ctx context.Context, id uuid.UUID, at *time.Time) error
	// SetClaimable marks the account as one a sign-on may claim by its
	// verified address (an import's, before its person signed in once), or
	// clears the mark; nothing for an account that does not exist.
	SetClaimable(ctx context.Context, id uuid.UUID, claimable bool) error
	// Claimable reports the mark SetClaimable sets.
	Claimable(ctx context.Context, id uuid.UUID) (bool, error)
	// ClearDisabledByProvider forgets that a provider disabled the account
	// (identity.managed_accounts): an admin enabled or disabled it by hand
	// since, so the provider's active true no longer enables it. Nothing
	// for an account no provider manages.
	ClearDisabledByProvider(ctx context.Context, id uuid.UUID) error
	// DisableAccountsOwnedBy disables the enabled accounts the owner owns
	// at at and returns their ids.
	DisableAccountsOwnedBy(ctx context.Context, ownerID uuid.UUID, at time.Time) ([]uuid.UUID, error)
	// ServiceAccountsOwnedBy lists the person's own service accounts,
	// disabled ones too, oldest first.
	ServiceAccountsOwnedBy(ctx context.Context, ownerIDs ...uuid.UUID) ([]User, error)

	// DemoAccountIDs lists the demo accounts (DEMO_MODE), personas and
	// visitors, oldest first.
	DemoAccountIDs(ctx context.Context) ([]uuid.UUID, error)
	// AnyAccount reports whether any account exists, erased ones included.
	AnyAccount(ctx context.Context) (bool, error)

	InsertPasskey(ctx context.Context, p Passkey) error
	// InsertNotice stores a notice to send (Kernel.Notify).
	InsertNotice(ctx context.Context, n Notice) error
	// ConfirmEmail records at at that the person redeemed a link mailed to
	// email, so an admin may recover the account; it does nothing when the
	// account's address is no longer email.
	ConfirmEmail(ctx context.Context, userID uuid.UUID, email string, at time.Time) error
	PasskeysOfUser(ctx context.Context, userID uuid.UUID) ([]Passkey, error)
	UpdatePasskeyUse(ctx context.Context, credentialID, credential []byte, at time.Time) error

	InviteByTokenHash(ctx context.Context, hash []byte) (Invite, error)
	InviteByID(ctx context.Context, id uuid.UUID) (Invite, error)
	// RevokeInvitesIssuedBy revokes the invitations an account issued.
	RevokeInvitesIssuedBy(ctx context.Context, userID uuid.UUID, at time.Time) error
	// AcceptInvite marks the invitation used; ErrInviteInvalid when it was
	// used, revoked or has expired.
	AcceptInvite(ctx context.Context, id, userID uuid.UUID, at time.Time) error
	// AdmitGuest stores a guest's access, or sets its end anew; DeleteGuest
	// forgets it, for a guest made a member.
	AdmitGuest(ctx context.Context, g Guest) error
	DeleteGuest(ctx context.Context, userID uuid.UUID) error
	// GuestsOf returns the access of those of ids that are guests.
	GuestsOf(ctx context.Context, ids []uuid.UUID) ([]Guest, error)

	// SignOnLinksOfUser lists an account's links, oldest first.
	SignOnLinksOfUser(ctx context.Context, userID uuid.UUID) ([]SignOnLink, error)
	// UsableSignOnLinksOfUser lists those of an account's links whose
	// issuer has a provider, the ones that sign in, oldest first.
	UsableSignOnLinksOfUser(ctx context.Context, userID uuid.UUID) ([]SignOnLink, error)
	// SignOnRules are the workspace's rules for single sign-on.
	SignOnRules(ctx context.Context) (SignOnRules, error)
	// ShareSignOnRules reads the rules and holds them until the transaction
	// ends, so they stay as read; LockSignOnRules holds them to change
	// them, waiting for every holder. They come first in the lock order:
	// the rules, the passkeys, the admins, the account (waysin.Of). Who holds
	// a passkey first (a sign-in, a passkey's removal) reads them without
	// holding them; turning "SSO only" on waits on that passkey anyway.
	ShareSignOnRules(ctx context.Context) (SignOnRules, error)
	LockSignOnRules(ctx context.Context) (SignOnRules, error)

	InsertSession(ctx context.Context, s Session) error
	// RevokeSession revokes one of the user's sessions; ErrNotFound when
	// the user has no such live session.
	RevokeSession(ctx context.Context, id, userID uuid.UUID, at time.Time) error
	SessionByTokenHash(ctx context.Context, hash []byte) (Session, error)
	SessionByID(ctx context.Context, id uuid.UUID) (Session, error)
	// Admission reads an account with its guest term and the key and
	// session named (nil for none), each only when it is the account's, in
	// one read; ErrNotFound when the account is gone.
	Admission(ctx context.Context, userID uuid.UUID, keyID, sessionID *uuid.UUID) (Admission, error)
	TouchSession(ctx context.Context, id uuid.UUID, at time.Time) error
	// SessionsOfUser lists the sessions that are neither revoked nor
	// expired at now and were used after liveSince, most recently used
	// first (Kernel.LiveSessions: those that sign in).
	SessionsOfUser(ctx context.Context, userID uuid.UUID, now, liveSince time.Time) ([]Session, error)
	RevokeSessionsOfUser(ctx context.Context, userID uuid.UUID, at time.Time) error

	// Workspace returns the stored settings, with 0 for an upload limit
	// that follows the server's bound; the row always exists.
	Workspace(ctx context.Context) (Workspace, error)
	// LockAdmins returns the enabled admins, locked until the transaction
	// ends.
	LockAdmins(ctx context.Context) ([]uuid.UUID, error)
	// LockUser holds an account until the transaction ends; only inside
	// InTx. Every removal of a way to sign in (a passkey, a sign-on link)
	// takes it before counting what is left, so the last way in stays.
	LockUser(ctx context.Context, userID uuid.UUID) error

	// Managers names, for those of ids an identity provider manages, that
	// provider and whether it manages the title too.
	Managers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Manager, error)

	// EmergencyAccounts lists the admins who keep their passkeys under
	// "SSO only" (docs/explanation/sign-on.md), oldest first; DeleteEmergencyAccount takes
	// one off the list, for an admin who is one no more.
	EmergencyAccounts(ctx context.Context) ([]uuid.UUID, error)
	DeleteEmergencyAccount(ctx context.Context, userID uuid.UUID) error
	// LockPasskeys holds every passkey until the transaction ends: the
	// first step of the lock order (waysin.Of) for a change that ends the
	// passkeys outside the emergency accounts.
	LockPasskeys(ctx context.Context) error
	// LockPasskeysOf holds an account's passkeys, ordered by id as
	// LockPasskeys takes them, for a change that deletes them all.
	LockPasskeysOf(ctx context.Context, userID uuid.UUID) error
	// EndPasskeySessionsOutside ends the live sessions of the passkeys of
	// everyone but guests and the emergency accounts and returns them;
	// DeletePasskeysOutside deletes those passkeys and returns their
	// owners, one per passkey.
	EndPasskeySessionsOutside(ctx context.Context, at time.Time) ([]Session, error)
	DeletePasskeysOutside(ctx context.Context) ([]uuid.UUID, error)
	// RevokeInvitesUnderSSOOnly revokes the pending invitations but guests'
	// and the operator's (created by nobody) and returns how many.
	RevokeInvitesUnderSSOOnly(ctx context.Context, at time.Time) (int, error)

	InsertAPIKey(ctx context.Context, k APIKey) error
	APIKeyByID(ctx context.Context, id uuid.UUID) (APIKey, error)
	// APIKeyLimits is the key with only what limits it (its owner, scopes,
	// channels, expiry and revocation), not its secret, name or uses:
	// PrincipalOf reads it, also in the work role, whose login may read
	// no more of a key.
	APIKeyLimits(ctx context.Context, id uuid.UUID) (APIKey, error)
	// APIKeysOfUser lists the keys that are neither revoked nor expired at
	// now, newest first.
	APIKeysOfUser(ctx context.Context, userID uuid.UUID, now time.Time) ([]APIKey, error)
	TouchAPIKey(ctx context.Context, id uuid.UUID, at time.Time) error
	// RevokeAPIKey revokes one of the user's keys; ErrNotFound when the
	// user has no such live key.
	RevokeAPIKey(ctx context.Context, id, userID uuid.UUID, at time.Time) error
	// RevokeAPIKeysOfUser revokes every live key of the user and returns
	// their ids.
	RevokeAPIKeysOfUser(ctx context.Context, userID uuid.UUID, at time.Time) ([]uuid.UUID, error)
	// DeleteOAuthTokensOfKey deletes a grant's tokens and refresh
	// families (docs/explanation/mcp-oauth.md), in the transaction that ends the grant.
	DeleteOAuthTokensOfKey(ctx context.Context, keyID uuid.UUID) error
	// EndOwnerAccessOfKey ends what is offered, waiting or granted for a
	// grant and returns the owners it ended something for.
	EndOwnerAccessOfKey(ctx context.Context, keyID uuid.UUID, at time.Time) ([]uuid.UUID, error)

	// OAuthTokenByHash is a stored access token by its hash (docs/explanation/mcp-oauth.md);
	// ErrNotFound for none.
	OAuthTokenByHash(ctx context.Context, hash []byte) (OAuthToken, error)
	// OAuthClientByID is a client; ErrNotFound for none.
	OAuthClientByID(ctx context.Context, id string) (OAuthClient, error)
	// OAuthClientsByIDs are the clients of these ids that exist.
	OAuthClientsByIDs(ctx context.Context, ids []string) ([]OAuthClient, error)
	// GrantedOwnerAccess is the owner access of handle (its id, or for a
	// mention the owner's message) that lets the grant keyID read for its
	// owner at now; ErrNotFound for none.
	GrantedOwnerAccess(ctx context.Context, keyID, handle uuid.UUID, now time.Time) (OwnerAccess, error)
	// EndAllOwnerAccess ends every open delegation, at at.
	EndAllOwnerAccess(ctx context.Context, at time.Time) error
	// StandingOwnerAccessOf is, per grant, until when a delegation the
	// owner granted on request lasts, for those that have one at now.
	StandingOwnerAccessOf(ctx context.Context, keyIDs []uuid.UUID, now time.Time) (map[uuid.UUID]time.Time, error)

	// PreferencesOf returns ErrNotFound for an account that never changed one.
	PreferencesOf(ctx context.Context, userID uuid.UUID) (Preferences, error)
	// ProfileOf returns ErrNotFound for an account that never changed its
	// profile.
	ProfileOf(ctx context.Context, userID uuid.UUID) (Profile, error)
	// Emit writes a realtime event; only inside InTx, so it commits with
	// the change it reports.
	Emit(ctx context.Context, e Event) error
}

// BlobStore keeps the avatar images. rho-kit's storage backends satisfy it,
// the same encrypted store as attachments (internal/app).
type BlobStore interface {
	Put(ctx context.Context, key string, r io.Reader, meta storage.ObjectMeta) error
	// Get returns an error wrapping storage.ErrObjectNotFound for a missing key.
	Get(ctx context.Context, key string) (io.ReadCloser, storage.ObjectMeta, error)
	// Delete succeeds for a missing key.
	Delete(ctx context.Context, key string) error
}

// Ceremonies keeps the server side of a passkey ceremony (its challenge)
// between the options and the browser's answer, for a short time. Take
// returns it once and forgets it; an unknown or expired id gives
// ErrCeremonyFailed. internal/identity/redis implements it.
type Ceremonies interface {
	Save(ctx context.Context, c Ceremony, ttl time.Duration) (id string, err error)
	Take(ctx context.Context, id string) (Ceremony, error)
}

// PasskeyOwner looks up the person a passkey answer names by its user
// handle, with their passkeys.
type PasskeyOwner func(handle []byte) (User, []Passkey, error)

// Authenticator runs the WebAuthn protocol: it builds the options for the
// browser and verifies its answers. internal/identity/webauthn implements
// it with go-webauthn. Options and answers are WebAuthn JSON.
type Authenticator interface {
	BeginRegistration(u User, existing []Passkey) (options, state []byte, err error)
	FinishRegistration(u User, existing []Passkey, state, answer []byte) (Credential, error)
	// BeginLogin starts a sign-in; with allowed it offers and accepts only
	// those passkeys (one person confirming who they are), otherwise any.
	BeginLogin(allowed []Passkey) (options, state []byte, err error)
	// FinishLogin verifies a sign-in; owner looks up the person the answer
	// names by user handle, with their passkeys.
	FinishLogin(state, answer []byte, owner PasskeyOwner) (User, Credential, error)
}

// Channels tells identity whether an account can read a channel, so a key
// is limited only to channels its account reaches (ADR 0009), and whom a
// guest shares a channel with (docs/explanation/guests.md). The chat module
// answers it (wired in internal/app); an error is a failure, not a "no".
type Channels interface {
	CanRead(ctx context.Context, userID, channelID uuid.UUID) (bool, error)
	// Invitable is CanRead for a channel a guest may be invited to: never
	// a direct conversation (docs/explanation/guests.md).
	Invitable(ctx context.Context, userID, channelID uuid.UUID) (bool, error)
	// CoMembers lists the accounts that share a channel with userID, the
	// account itself among them: all a guest sees of the people (docs/explanation/guests.md).
	CoMembers(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}

// Audit records what identity does for the audit log (CMP-1): sign-ins,
// sessions, invitations, keys and accounts. The audit module answers it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Limiter bounds how often a key is used; the api gives rho-kit's keyed
// rate limiter.
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// ClientKey is the part of the request's client address that one client
// holds, for per-address limits: an IPv4 address, or an IPv6 address's
// /64 (clientip.Key); "unknown" for none.
func ClientKey(ctx context.Context) string {
	return cmp.Or(clientip.Key(audit.RequestFrom(ctx).IP), "unknown")
}

// Allow takes one call of key from limiter; nil allows everything.
func Allow(ctx context.Context, limiter Limiter, key string) error {
	if limiter == nil {
		return nil
	}
	allowed, _, err := limiter.Allow(ctx, key)
	if err != nil {
		return fmt.Errorf("rate limit: %w", err)
	}
	if !allowed {
		return ErrRateLimited
	}
	return nil
}

// AccountMail mails the link of an invitation or an admin's recovery to
// its address (the delivery module, through the operator's mail server).
// It goes at once, not through the notices: the link is a secret no table
// keeps, and the admin who asked learns that it failed and asks again.
// Without it nobody but the operator recovers an account, every link is
// handed over, and no Notice is written.
type AccountMail interface {
	// Invitation mails a new person at to the link of by's invitation,
	// valid until until; an error when it did not go.
	Invitation(ctx context.Context, by uuid.UUID, to, link string, until time.Time) error
	// Recovery mails the link of an invitation that adds a passkey to the
	// enabled account userID, valid until until; an error when it did not
	// go.
	Recovery(ctx context.Context, userID uuid.UUID, link string, until time.Time) error
}
