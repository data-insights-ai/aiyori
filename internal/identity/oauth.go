// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// OAuth sign-in of MCP clients (docs/explanation/mcp-oauth.md). A grant is an APIKey with
// ClientID set: everything that holds for a key holds for it. Its tokens
// are opaque, prefixed for secret scanners, and stored as SHA-256 hashes,
// looked up on every call like a key, so a revocation holds on the next
// call.
const (
	// AccessTokenPrefix starts an access token, RefreshTokenPrefix a
	// refresh token; AuthorizationCodePrefix a code.
	AccessTokenPrefix       = "aiyori_oat_" //nolint:gosec // G101: a token prefix, no credential
	RefreshTokenPrefix      = "aiyori_ort_" //nolint:gosec // G101: a token prefix, no credential
	AuthorizationCodePrefix = "aiyori_oac_"
	// AccessTokenLifetime is how long an access token works.
	AccessTokenLifetime = time.Hour
	// MCPPath is the one resource a grant reaches (RFC 8707): the MCP
	// endpoint, relative to the public URL.
	MCPPath = "/api/v1/mcp"
)

// MCPResource is the resource indicator of the MCP endpoint at public, the
// value a client sends as resource and the audience of every grant.
func MCPResource(public *url.URL) string {
	return strings.TrimSuffix(public.String(), "/") + MCPPath
}

// MCPOAuth says whether MCP clients may sign in with OAuth.
type MCPOAuth string

// The choices: never, every client, or only clients registered in
// advance and clients whose metadata document's host the workspace lists
// (Workspace.MCPOAuthHosts), never a dynamically registered one.
const (
	MCPOAuthOff   MCPOAuth = "off"
	MCPOAuthOn    MCPOAuth = "on"
	MCPOAuthHosts MCPOAuth = "hosts"
)

// Valid reports whether m is one of the choices.
func (m MCPOAuth) Valid() bool { return m == MCPOAuthOff || m == MCPOAuthOn || m == MCPOAuthHosts }

// AllowsClient reports whether the workspace lets a client sign in: on
// lets every one, hosts those registered in advance and metadata clients
// whose document host it lists, off none.
func (w Workspace) AllowsClient(c OAuthClient) bool {
	switch w.MCPOAuth {
	case MCPOAuthOn:
		return true
	case MCPOAuthHosts:
		return c.Source == OAuthSourceRegistered || (c.Source == OAuthSourceMetadata && slices.Contains(w.MCPOAuthHosts, RedirectHost(c.ID)))
	}
	return false
}

// RedirectHost is the host of a URL, lower case, without port: what
// MCPOAuthHosts lists.
func RedirectHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// OAuthSource is how an MCP client became known.
type OAuthSource string

// The sources: registered in advance by an admin, read from its Client ID
// Metadata Document, or registered by itself (Dynamic Client
// Registration), which anyone can do.
const (
	OAuthSourceRegistered OAuthSource = "registered"
	OAuthSourceMetadata   OAuthSource = "metadata"
	OAuthSourceDynamic    OAuthSource = "dynamic"
)

// OAuthClient is an MCP client. ID is its client_id: an https URL whose
// Client ID Metadata Document named it, or one Aiyori chose.
type OAuthClient struct {
	ID           string
	Source       OAuthSource
	Name         string
	RedirectURIs []string
	// SecretHash is the SHA-256 of a confidential client's secret; nil
	// for a public client, which proves itself with PKCE alone.
	SecretHash []byte
	CreatedAt  time.Time
	// FetchedAt is when its metadata document was last read.
	FetchedAt time.Time
	// GrantedAt is when a person first granted it; nil while nobody did.
	GrantedAt *time.Time
	// DeletedAt is when an admin deleted a client registered in advance;
	// it signs in no more, and its grants ended with it.
	DeletedAt *time.Time
}

// OAuthToken is a stored access token of a grant; its refresh state is
// the grant's OAuthRefreshFamily.
type OAuthToken struct {
	Hash []byte
	// KeyID is the grant, ClientID its client.
	KeyID     uuid.UUID
	ClientID  string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// OAuthRefreshFamily is the refresh state of a grant for its whole life
// (rho-kit's server.Family): Hash the SHA-256 of the family only its
// refresh tokens carry, CurrentHash the token that rotates next, and the
// previous token with its use and sealed answer for the retry minute.
type OAuthRefreshFamily struct {
	Hash           []byte
	KeyID          uuid.UUID
	ClientID       string
	CreatedAt      time.Time
	ExpiresAt      time.Time
	CurrentHash    []byte
	PreviousHash   []byte
	PreviousUsedAt *time.Time
	Successor      []byte
}

// OwnerAccess lets a grant read with its owner's memberships (docs/explanation/mcp-oauth.md)
// through its handle (its ID, or for a mention the owner's MessageID),
// which the tool sends with each call that reads for the owner: asked
// for by the tool and decided by the owner, or offered by the owner's
// message to the tool, which the tool then asks with.
type OwnerAccess struct {
	ID       uuid.UUID
	KeyID    uuid.UUID
	OwnerID  uuid.UUID
	Kind     OwnerAccessKind
	Scopes   []string
	Channels []uuid.UUID
	Reason   string
	// ChannelID and MessageID are the owner's message to the tool that a
	// mention answers; it ends when the tool posts in ChannelID.
	ChannelID, MessageID *uuid.UUID
	State                OwnerAccessState
	CreatedAt            time.Time
	DecidedAt            *time.Time
	Until                *time.Time
}

// OwnerAccessKind is how an OwnerAccess came about.
type OwnerAccessKind string

// The kinds: asked by the tool on its own (requestOwnerAccess), or
// answering the owner's own message to it.
const (
	OwnerAccessAsked   OwnerAccessKind = "asked"
	OwnerAccessMention OwnerAccessKind = "mention"
)

// OwnerAccessState is where an OwnerAccess stands.
type OwnerAccessState string

// The states: offered by the owner's message until the tool asks with
// it, waiting for the owner, granted until Until, refused, ended.
const (
	OwnerAccessOffered OwnerAccessState = "offered"
	OwnerAccessWaiting OwnerAccessState = "waiting"
	OwnerAccessGranted OwnerAccessState = "granted"
	OwnerAccessRefused OwnerAccessState = "refused"
	OwnerAccessEnded   OwnerAccessState = "ended"
)

// OwnerReading is what a call reads with when it names a granted handle
// of its grant: the owner's memberships, narrowed to that handle's read
// scopes the grant holds and, unless nil, to its channels.
type OwnerReading struct {
	Handle   uuid.UUID
	Owner    uuid.UUID
	Role     Role
	Scopes   []string
	Channels []uuid.UUID
}

// OwnerAccessHeader is where a connected tool names the handle a call
// reads for its owner with.
const OwnerAccessHeader = "Aiyori-Owner-Access"

// InvocationHeader is where an external agent presents the read handle
// of its invocation (the envelope's handle) beside its own key or grant.
const InvocationHeader = "Aiyori-Invocation"

// ErrOwnerHandle refuses a call whose handle does not let its grant read
// for the owner now: unknown, another grant's, not granted, or over.
var ErrOwnerHandle = fmt.Errorf("%w: the %s handle does not let this tool read for its owner now", ErrForbidden, OwnerAccessHeader)

// ViaGrant reports whether the caller is a connected MCP tool, with an
// OAuth grant's access token (docs/explanation/mcp-oauth.md).
func (p Principal) ViaGrant() bool { return p.Client != "" }

// AsOwner is the caller reading with its owner's memberships for a read
// operation needing scope, and false when its owner does not let it:
// the owner's account, the grant's id, only the lent read scopes and
// channels, and ReadsFor the tool's account, so it never writes, never
// acts as admin and is audited as the tool.
func (p Principal) AsOwner(scope string) (Principal, bool) {
	if p.Reading == nil || !slices.Contains(p.Reading.Scopes, scope) {
		return Principal{}, false
	}
	return Principal{
		UserID: p.Reading.Owner, Role: p.Reading.Role, KeyID: p.KeyID, Scopes: p.Reading.Scopes, Channels: p.Reading.Channels,
		Client: p.Client, ReadsFor: p.UserID, Handle: p.Reading.Handle, Until: p.Until, operation: scope,
	}, true
}

// TokenHash is the stored form of an OAuth token or code.
func TokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// ErrGrantOnly refuses what only the access token of a grant may do.
var ErrGrantOnly = fmt.Errorf("%w: only a connected MCP tool's access token may do this", ErrForbidden)

// AuthenticateGrant returns the caller an OAuth access token belongs to:
// the grant's service account narrowed like its key, with Client set, so
// the middleware lets it in only at the MCP endpoint. Every failure of the
// token is ErrUnauthenticated. While the workspace's mcpOAuth refuses the
// client, its tokens do not work. handle, when not empty, is the owner
// access the call reads for its owner with (OwnerAccessHeader);
// ErrOwnerHandle when it does not let the grant read now.
func (s *Service) AuthenticateGrant(ctx context.Context, token, handle string) (Principal, error) {
	now := s.now()
	t, key, err := s.liveGrant(ctx, token, now)
	if err != nil {
		return Principal{}, err
	}
	owner, err := s.store.UserByID(ctx, key.UserID)
	if err != nil {
		return Principal{}, fmt.Errorf("look up grant's account: %w", err)
	}
	end, ok, err := s.usable(ctx, owner, now)
	if err != nil || !ok {
		return Principal{}, cmp.Or(err, ErrUnauthenticated)
	}
	if err := s.keyHolder(ctx, owner); err != nil {
		return Principal{}, err
	}
	w, err := s.allowedClient(ctx, *key.ClientID)
	if err != nil {
		return Principal{}, err
	}
	if key.LastUsedAt == nil || now.Sub(*key.LastUsedAt) >= s.settings.TouchInterval {
		if err := s.store.TouchAPIKey(ctx, key.ID, now); err != nil {
			return Principal{}, fmt.Errorf("record grant use: %w", err)
		}
	}
	p := keyPrincipal(owner, key)
	p.Until = earliest(earliest(key.ExpiresAt, end), t.ExpiresAt)
	if handle != "" {
		if p.Reading, err = s.ownerReading(ctx, w, key, owner, handle, now); err != nil {
			return Principal{}, err
		}
	}
	return p, nil
}

// liveGrant is the unexpired access token and its live grant;
// ErrUnauthenticated for anything else.
func (s *Service) liveGrant(ctx context.Context, token string, now time.Time) (OAuthToken, APIKey, error) {
	if !strings.HasPrefix(token, AccessTokenPrefix) {
		return OAuthToken{}, APIKey{}, ErrUnauthenticated
	}
	t, err := s.store.OAuthTokenByHash(ctx, TokenHash(token))
	switch {
	case errors.Is(err, ErrNotFound):
		return OAuthToken{}, APIKey{}, ErrUnauthenticated
	case err != nil:
		return OAuthToken{}, APIKey{}, fmt.Errorf("look up token: %w", err)
	case !now.Before(t.ExpiresAt):
		return OAuthToken{}, APIKey{}, ErrUnauthenticated
	}
	key, err := s.store.APIKeyByID(ctx, t.KeyID)
	switch {
	case errors.Is(err, ErrNotFound):
		return OAuthToken{}, APIKey{}, ErrUnauthenticated
	case err != nil:
		return OAuthToken{}, APIKey{}, fmt.Errorf("look up grant: %w", err)
	case key.ClientID == nil || key.Revoked || !now.Before(key.ExpiresAt):
		return OAuthToken{}, APIKey{}, ErrUnauthenticated
	}
	return t, key, nil
}

// allowedClient is the workspace while it lets the client sign in;
// ErrUnauthenticated otherwise.
func (s *Service) allowedClient(ctx context.Context, clientID string) (Workspace, error) {
	w, err := s.store.Workspace(ctx)
	if err != nil {
		return Workspace{}, fmt.Errorf("read the workspace: %w", err)
	}
	client, err := s.store.OAuthClientByID(ctx, clientID)
	if err != nil {
		return Workspace{}, fmt.Errorf("look up client: %w", err)
	}
	if client.DeletedAt != nil || !w.AllowsClient(client) {
		return Workspace{}, ErrUnauthenticated
	}
	return w, nil
}

// IsReadScope reports whether scope is an ordinary read scope,
// "<tag>:read": the only kind an owner lends a connected tool.
func IsReadScope(scope string) bool { return strings.HasSuffix(scope, ":read") }

// Grantable reports whether consent may grant scope to a connected tool
// (docs/explanation/mcp-oauth.md): a scope keys may carry, but never an area's admin scope,
// assistant-confirmation:write or a provisioning scope.
func (s Settings) Grantable(scope string) bool {
	return slices.Contains(s.Scopes, scope) && !IsAdminScope(scope) && scope != ScopeAssistantConfirmationWrite &&
		!s.Provisioning(scope) && s.MayCarry(scope, RoleMember)
}

// GrantableScopes are the scopes consent may grant, sorted: what the
// protected resource's metadata lists.
func (s Settings) GrantableScopes() []string {
	out := slices.DeleteFunc(slices.Clone(s.Scopes), func(scope string) bool { return !s.Grantable(scope) })
	slices.Sort(out)
	return out
}

// RecordOwnerRead records that a connected tool called operationID with
// its owner's memberships (p from Principal.AsOwner): as the tool's
// account and grant, naming the owner, so the log shows who read what for
// whom.
func (s *Service) RecordOwnerRead(ctx context.Context, p Principal, operationID string) {
	s.audit.Record(ctx, audit.Entry{
		Action: audit.OwnerRead, Actor: p.ReadsFor, KeyID: p.KeyID, Target: KeyTarget(p.KeyID), Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"owner": p.UserID.String(), "client": p.Client, "operation": operationID, "handle": p.Handle.String()},
	})
}
