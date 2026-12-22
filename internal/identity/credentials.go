// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/security/v2/apikey"
)

// Session is one signed-in browser or device. Only the hash of its token is
// stored; the token itself lives in the cookie.
type Session struct {
	ID         uuid.UUID
	TokenHash  []byte
	UserID     uuid.UUID
	UserAgent  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	Revoked    bool
	// SignOnProvider and SignOnLink are the provider and link whose sign-in
	// started the session, and SignOnSIDHash the provider's session then
	// (SIDHash, so a sid of any length fits); the provider's back-channel
	// logout ends it by them (docs/explanation/sign-on.md). Nil and empty for a passkey's.
	SignOnProvider *uuid.UUID
	SignOnLink     *uuid.UUID
	SignOnSIDHash  string
	// Passkey is the passkey whose sign-in or registration started the
	// session, which removing it ends; nil for a sign-on's.
	Passkey *uuid.UUID
	// AuthenticatedAt is when the person proved who they are for it: a
	// passkey's, or a sign-on's that asked the provider to authenticate
	// again (signon.SignOnStart.Fresh); nil otherwise. A recent one makes
	// the session a fresh sign-in (FreshSession).
	AuthenticatedAt *time.Time
}

// SignedIn is the result of a successful registration or sign-in: the
// person and the token for the session cookie.
type SignedIn struct {
	User      User
	SessionID uuid.UUID
	Token     string
	ExpiresAt time.Time
	// Replaced is the browser's session the sign-in ended, or nobody's
	// (sessions.Start, sessions.EndReplaced).
	Replaced Principal
}

// NewToken returns a random token for a cookie or a link, and the hash
// that is stored instead of it.
func NewToken(random io.Reader) (token string, hash []byte, err error) {
	raw := make([]byte, 32)
	if _, err := io.ReadFull(random, raw); err != nil {
		return "", nil, fmt.Errorf("identity: random token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	sum := apikey.Hash(token) // SHA-256, as every token of ours is stored
	return token, sum[:], nil
}

// SIDHash is how a provider's session (the sid claim) is stored and
// compared: SHA-256 in hex, so a sid of any length fits; "" for none.
func SIDHash(sid string) string {
	if sid == "" {
		return ""
	}
	sum := apikey.Hash(sid)
	return hex.EncodeToString(sum[:])
}

// SignOnLink connects an account to a provider's subject. The provider
// and its subject identify the person; an address never does.
type SignOnLink struct {
	ID     uuid.UUID
	UserID uuid.UUID
	// ProviderID is the provider the link was made through, the only one
	// it signs in with.
	ProviderID uuid.UUID
	// Issuer is the provider's, as read with the link.
	Issuer     string
	Subject    string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	// ProviderName is the name of the link's provider, for the person's
	// list; empty when it has none.
	ProviderName string
}

// adminLevel starts the level of an area's admin scopes (ADR 0009).
const adminLevel = "admin-"

// AdminScope is the admin scope that goes with an ordinary scope
// "<tag>:read" or "<tag>:write": "<tag>:admin-read" or
// "<tag>:admin-write", which lets an admin's key use admin rights in
// that area at that level. api.AdminScope names the same.
func AdminScope(scope string) string {
	area, level, _ := strings.Cut(scope, ":")
	return area + ":" + adminLevel + level
}

// IsAdminScope reports whether scope is an area's admin scope, which only
// an admin account's key may carry.
func IsAdminScope(scope string) bool {
	_, level, _ := strings.Cut(scope, ":")
	return strings.HasPrefix(level, adminLevel)
}

// APIKeyPrefix starts every new token, so secret scanners can find leaked
// ones (.gitleaks.toml).
const APIKeyPrefix = "aiyori"

// legacyAPIKeyPrefix started the tokens issued before APIKeyPrefix; such
// keys keep working until they expire. Only the secret is hashed and the
// key is looked up by its id, so a token verifies the same under either.
const legacyAPIKeyPrefix = "omk"

// MaxKeyChannels is the most channels a key can be limited to; the realtime
// token carries them all.
const MaxKeyChannels = 50

// APIKey is the stored record of a key: never its secret.
type APIKey struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	Name       string
	SecretHash []byte
	Scopes     []string
	// Channels limits the key to these channels (ADR 0009); nil reaches every
	// channel its account reaches. Set at creation, never changed.
	Channels   []uuid.UUID
	CreatedBy  *uuid.UUID
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastUsedAt *time.Time
	Revoked    bool
	// RunID is the script's run a key was made for (docs/explanation/agent-tools.md), nil for any
	// other key; such a key is deleted when its run ends.
	RunID *uuid.UUID
	// ClientID is the OAuth client of a grant (docs/explanation/mcp-oauth.md), nil for an API
	// key. A grant's SecretHash matches no key token.
	ClientID *string
	// OwnerMessageYes: the grant's owner chose at consent that their own
	// message to the tool is their yes to reading for them (docs/explanation/mcp-oauth.md).
	OwnerMessageYes bool
}

// IssuedAPIKey is a new key and its token, which is shown only now.
type IssuedAPIKey struct {
	Key   APIKey
	Token string
}

// NewAPIKey is what a person asks for when creating a key.
type NewAPIKey struct {
	Name   string
	Scopes []string
	// Channels is optional: nil for the account's full reach, otherwise 1
	// to MaxKeyChannels channels the account can read.
	Channels []uuid.UUID
	// ExpiresAt is optional; the default is Settings.APIKeyLifetime.
	ExpiresAt *time.Time
}

// Invite lets one person join, or add a passkey to their existing account
// (which is also how a person who lost every passkey gets back in).
type Invite struct {
	ID         uuid.UUID
	Email      string
	Role       Role
	TokenHash  []byte
	CreatedBy  *uuid.UUID
	CreatedAt  time.Time
	ExpiresAt  time.Time
	AcceptedAt *time.Time
	// RevokedAt is set when an admin's newer invitation for the address
	// replaced it, or its issuer was demoted or disabled.
	RevokedAt *time.Time
	// AdminOnly says that issuing it needed an admin: it works only while
	// its issuer is one.
	AdminOnly bool
	// ChannelIDs and GuestUntil are set for a guest's invitation alone:
	// the channels it joins once accepted, and when its access ends.
	ChannelIDs []uuid.UUID
	GuestUntil *time.Time
	// Mailed says its link went by mail to Email and was never shown, so
	// redeeming it confirms the address (Store.ConfirmEmail).
	Mailed bool
	// MailState is where the mail of a mailed invitation stands, which a
	// job sends (invitations.SendMails); "" for one of an earlier release,
	// whose mail went in its request. MailAttempts counts the failed sends.
	MailState    MailState
	MailAttempts int
	// MailNextAt is when the mail is due: the next attempt after a failed
	// send, or the end of the lease of one under way; nil is now.
	MailNextAt *time.Time
}

// MailState is where an invitation's mail stands.
type MailState string

// The states of an invitation's mail: queued or being tried again, at the
// mail server, or given up after the job's attempts.
const (
	MailSending MailState = "sending"
	MailSent    MailState = "sent"
	MailFailed  MailState = "failed"
)

// Guest is the access of a guest account (docs/explanation/guests.md): until when, and who
// invited it. The sweep disables it at ExpiresAt; an admin extends it.
type Guest struct {
	UserID    uuid.UUID
	ExpiresAt time.Time
	InvitedBy *uuid.UUID
	CreatedAt time.Time
}

// NeedsAdmin reports whether the invitation works only while its issuer
// is an admin: for a role only an admin grants (Role.NeedsAdminToGrant),
// or issued where only admins invite.
func (i Invite) NeedsAdmin() bool {
	return i.Role.NeedsAdminToGrant() || i.AdminOnly
}

// UsableAt reports whether the invitation can still be accepted.
func (i Invite) UsableAt(now time.Time) bool {
	return i.AcceptedAt == nil && i.RevokedAt == nil && now.Before(i.ExpiresAt)
}

// Passkey is a credential a person registered.
type Passkey struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	Credential Credential
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// Credential is what the Authenticator needs to verify a passkey: its id
// and its stored state (public key, signature counter, flags), opaque to
// the service.
type Credential struct {
	ID   []byte
	Data []byte
}

// CeremonyKind says what a ceremony is for.
type CeremonyKind string

// The ceremonies.
const (
	CeremonyRegistration CeremonyKind = "registration"
	CeremonyLogin        CeremonyKind = "login"
)

// Ceremony is the state between a passkey ceremony's options and the
// browser's answer.
type Ceremony struct {
	Kind  CeremonyKind `json:"kind"`
	State []byte       `json:"state"`
	// For a registration: the invitation and the account the passkey is for,
	// which exists already when New is false. For a confirming sign-in
	// (accounts.BeginLogin): the person and the session it confirms.
	InviteID    uuid.UUID `json:"inviteId,omitzero"`
	UserID      uuid.UUID `json:"userId,omitzero"`
	SessionID   uuid.UUID `json:"sessionId,omitzero"`
	New         bool      `json:"new,omitzero"`
	Email       string    `json:"email,omitempty"`
	Role        Role      `json:"role,omitempty"`
	DisplayName string    `json:"displayName,omitempty"`
	Handle      []byte    `json:"handle,omitempty"`
	PasskeyName string    `json:"passkeyName,omitempty"`
}

// SignOnRules are the workspace's rules for single sign-on.
type SignOnRules struct {
	// SSOOnly lets only admins sign in or register with a passkey.
	SSOOnly bool
}
