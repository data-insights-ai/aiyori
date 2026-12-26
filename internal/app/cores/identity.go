// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package cores

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/observability/v2/promutil"
	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/observing"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
	"github.com/data-insights-ai/aiyori/internal/identity/guests"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/notices"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
	"github.com/data-insights-ai/aiyori/internal/identity/passkeys"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	identityredis "github.com/data-insights-ai/aiyori/internal/identity/redis"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
	"github.com/data-insights-ai/aiyori/internal/identity/webauthn"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// The sign-ins, registrations and sign-ons that start a minute
// (identity.WithStartLimits): StartPrefixRate from one client prefix
// (StartPrefixLimiter), enough for an office behind one address whose
// people all sign in at nine; StartBackstopRate from every address
// together (StartBackstopLimiter), far above any workspace's peak and far
// below what fills Redis (100,000 ceremonies of about half a KiB for the
// five minutes each lasts).
const (
	StartPrefixLimiter   = "sign-in-starts-per-prefix"
	StartPrefixRate      = 300
	StartBackstopLimiter = "sign-in-starts"
	StartBackstopRate    = 20000
)

// Dynamic Client Registration a minute (docs/explanation/mcp-oauth.md, oauth.WithRegistrationLimits):
// OAuthRegistrationPrefixRate from one client prefix, enough for a team
// connecting its tools at once; OAuthRegistrationRate from every address,
// far above what people connect and far below what fills the table
// before the sweep deletes the clients nobody granted.
const (
	OAuthRegistrationPrefixLimiter = "oauth-registrations-per-prefix"
	OAuthRegistrationPrefixRate    = 20
	OAuthRegistrationLimiter       = "oauth-registrations"
	OAuthRegistrationRate          = 600
)

// A connected tool's requests to read for its owner that wait for them, a
// day per grant (docs/explanation/mcp-oauth.md, oauth.WithOwnerRequestLimit): each mails the
// owner, and refusing one frees a waiting slot, so this bounds the mails
// a tool sends; far above what an owner answers in a day.
const (
	OwnerRequestLimiter = "oauth-owner-requests-per-grant"
	OwnerRequestRate    = 20
	OwnerRequestWindow  = 24 * time.Hour
)

// The invitations of someone who is no admin, a day per person
// (invitations.WithMemberLimit), where the workspace lets everyone invite:
// each may be mailed to any address they name. It lets one full request
// through (invitations.MaxInvites).
const (
	MemberInviteLimiter = "invitations-per-member"
	MemberInviteRate    = invitations.MaxInvites
	MemberInviteWindow  = 24 * time.Hour
)

// OAuthRegistrations counts Dynamic Client Registrations, on the default
// registry (OAuthRegistrationsHigh in deploy/compose/prometheus/rules.yml):
// registration is open to anyone, so a flood is seen there.
func OAuthRegistrations() prometheus.Counter {
	return promutil.MustRegisterOrGet(prometheus.DefaultRegisterer, prometheus.NewCounter(prometheus.CounterOpts{
		Name: "aiyori_oauth_registrations_total",
		Help: "OAuth clients registered over Dynamic Client Registration.",
	}))
}

// UploadLimits are the server's bounds the workspace's upload settings
// stay within: chat's.
var UploadLimits = identity.Limits{MaxUploadSize: chat.MaxAttachmentSize, MaxAttachments: chat.MaxAttachments}

// NewIdentity builds identity's core on a store and Redis with options.
type NewIdentity func(identity.Store, goredis.Cmdable, ...identity.Option) *identity.Service

// Identity returns the builder of the identity core once the
// infrastructure exists, for the workspace at public, which browsers send
// as origin. It checks the configuration and reads the API key scopes from
// the contract first, so a role fails at start and not when the router is
// built. sessionLength, when not zero, is the sessions' lifetime and idle
// timeout: a demo visit's (DEMO_VISIT_LENGTH).
func Identity(public *url.URL, origin string, sessionLength time.Duration) (NewIdentity, *identityhttp.Scopes, error) {
	authenticator, err := webauthn.New(public.Hostname(), origin)
	if err != nil {
		return nil, nil, err
	}
	scopes, err := identityhttp.LoadScopes()
	if err != nil {
		return nil, nil, err
	}
	settings := identity.Settings{
		PublicURL: public, Scopes: scopes.Names(), ScopeRoles: scopes.Roles(), ProvisioningScopes: scopes.Provisioning(),
		Limits: UploadLimits, SessionLifetime: sessionLength, IdleTimeout: sessionLength,
	}
	build := func(store identity.Store, redis goredis.Cmdable, opts ...identity.Option) (*identity.Service, error) {
		return identity.NewService(store, identityredis.NewCeremonies(redis), authenticator, settings, opts...)
	}
	if _, err := build(nil, nil); err != nil {
		return nil, nil, fmt.Errorf("identity: %w", err)
	}
	return func(store identity.Store, redis goredis.Cmdable, opts ...identity.Option) *identity.Service {
		service, _ := build(store, redis, opts...) // the same settings passed the check above
		return service
	}, scopes, nil
}

// ResetIdentity returns the builder of the demo reset's identity core,
// with opts (demo mode), on a store: the reset's transaction for its
// guard, the owner's pool for the personas' keys. It needs no ceremonies
// and no passkeys.
func ResetIdentity(public *url.URL, opts ...identity.Option) (func(identity.Store) *identity.Service, error) {
	scopes, err := identityhttp.LoadScopes()
	if err != nil {
		return nil, err
	}
	settings := identity.Settings{
		PublicURL: public, Scopes: scopes.Names(), ScopeRoles: scopes.Roles(), ProvisioningScopes: scopes.Provisioning(),
		Limits: UploadLimits,
	}
	if _, err := identity.NewService(nil, nil, nil, settings, opts...); err != nil {
		return nil, fmt.Errorf("identity: %w", err)
	}
	return func(store identity.Store) *identity.Service {
		service, _ := identity.NewService(store, nil, nil, settings, opts...) // the same settings passed the check above
		return service
	}, nil
}

// OperatorIdentity is identity's core for the operator's roles on the
// host: it needs no ceremonies and no passkeys.
func OperatorIdentity(store identity.Store, public *url.URL, opts ...identity.Option) (*identity.Service, error) {
	return identity.NewService(store, nil, nil, identity.Settings{PublicURL: public, Limits: UploadLimits}, opts...)
}

// IdentityStore is identity's store with the ports of its parts, which
// identity/postgres and identitytest implement.
type IdentityStore interface {
	signon.Store
	pictures.Store
	externalagents.Store
	people.Store
	records.Store
	visitors.Store
	invitations.Store
	sessions.Store
	settings.Store
	passkeys.Store
	guests.Store
	emergency.Store
	provisioning.Store
	hosts.Store
	notices.Store
	oauth.Store
}

// IdentityOptions are the options of identity's parts.
type IdentityOptions struct {
	SignOn      []signon.Option
	Pictures    []pictures.Option
	Invitations []invitations.Option
	OAuth       []oauth.Option
}

// IdentityParts builds identity's parts (internal/identity/<part>) on its
// core and the store that implements their ports; a sign-on hands its
// picture to pictures.
func IdentityParts(core *identity.Service, store IdentityStore, opts IdentityOptions) module.IdentityParts {
	pics := pictures.New(core, store, opts.Pictures...)
	return module.IdentityParts{
		SignOn:          signon.New(core, store, append(slices.Clip(opts.SignOn), signon.WithPictures(pics))...),
		Pictures:        pics,
		ServiceAccounts: externalagents.New(core, store),
		People:          people.New(core, store),
		Records:         records.New(core, store),
		Visitors:        visitors.New(core, store),
		Accounts:        accounts.New(core, store),
		Invitations:     invitations.New(core, store, opts.Invitations...),
		Sessions:        sessions.New(core, store),
		Keys:            keys.New(core, store),
		Settings:        settings.New(core, store),
		Passkeys:        passkeys.New(core, store),
		Guests:          guests.New(core, store),
		Emergency:       emergency.New(core, store),
		Provisioning:    provisioning.New(core, store),
		Hosts:           hosts.New(core, store),
		Notices:         notices.New(core, store),
		OAuth:           newOAuth(core, store, opts.OAuth),
	}
}

// IdentityHandlers is identity's HTTP adapter on its core and parts;
// scopes lists what keys may carry.
func IdentityHandlers(
	core *identity.Service, parts module.IdentityParts, scopes *identityhttp.Scopes, logger *slog.Logger,
) *identityhttp.Handlers {
	return identityhttp.NewHandlers(core, identityServed(parts), scopes, logger)
}

// identityServed are the parts identity's public HTTP adapter serves, named
// one by one: least privilege at the public boundary. The parts that check
// no caller by design (Visitors, which mints demo keys, and Provisioning)
// stay out, so no handler can reach them.
func identityServed(p module.IdentityParts) identityhttp.Parts {
	return identityhttp.Parts{
		Accounts: p.Accounts, SignOn: p.SignOn, Pictures: p.Pictures, ServiceAccounts: p.ServiceAccounts,
		People: p.People, Records: p.Records, Invitations: p.Invitations, Sessions: p.Sessions, Keys: p.Keys,
		Settings: p.Settings, Passkeys: p.Passkeys, Guests: p.Guests, Emergency: p.Emergency, Hosts: p.Hosts,
		OAuth: p.OAuth,
	}
}

// ReadableChannels answers identity's Channels port from chat, which is
// built after identity: Chats returns it once it exists.
type ReadableChannels struct{ Chats func() *chat.Service }

// CanRead implements identity.Channels.
func (r ReadableChannels) CanRead(ctx context.Context, userID, channelID uuid.UUID) (bool, error) {
	return found(r.Chats().Readable(ctx, userID, channelID))
}

// Invitable implements identity.Channels.
func (r ReadableChannels) Invitable(ctx context.Context, userID, channelID uuid.UUID) (bool, error) {
	return found(r.Chats().Invitable(ctx, userID, channelID))
}

// found is a check's answer: ErrNotFound is no, any other error a failure.
func found(err error) (bool, error) {
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, chat.ErrNotFound):
		return false, nil
	}
	return false, err
}

// CoMembers implements identity.Channels.
func (r ReadableChannels) CoMembers(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return r.Chats().CoMembers(ctx, userID)
}

// AdmitGuest adds a guest to the channels of its invitation, which
// identity names (guest.admitted).
func AdmitGuest(terms *guests.Service, rooms *channels.Service) func(ctx context.Context, userID uuid.UUID) error {
	return func(ctx context.Context, userID uuid.UUID) error {
		ids, err := terms.Channels(ctx, userID)
		if err != nil {
			return fmt.Errorf("guest channels: %w", err)
		}
		return rooms.AdmitGuest(ctx, userID, ids)
	}
}

// Disabled ends what a disabled or erased account observed and tells the
// partners of its direct conversations (account.disabled).
func Disabled(observed *observing.Service, rooms *channels.Service) func(ctx context.Context, userID uuid.UUID) error {
	return func(ctx context.Context, userID uuid.UUID) error {
		if err := observed.EndObserving(ctx, userID); err != nil {
			return err
		}
		return rooms.TellDirectPartners(ctx, userID)
	}
}

// newOAuth is the MCP clients' authorization server. It fails only on a
// public URL the protocol cannot use, which the configuration refused
// before (app.parsePublicURL: an https origin), so a failure is a bug.
func newOAuth(core *identity.Service, store IdentityStore, opts []oauth.Option) *oauth.Service {
	s, err := oauth.New(core, store, opts...)
	if err != nil {
		panic(err)
	}
	return s
}
