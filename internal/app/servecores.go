// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"log/slog"
	"uuid"

	kitratelimit "github.com/bds421/rho-kit/app/ratelimit/v2"
	kitapp "github.com/bds421/rho-kit/app/v2"
	oauthserver "github.com/bds421/rho-kit/auth/oauth2/server/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	chatredis "github.com/data-insights-ai/aiyori/internal/chat/redis"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/availability"
	notifyhttp "github.com/data-insights-ai/aiyori/internal/notify/httpapi"
	notifypostgres "github.com/data-insights-ai/aiyori/internal/notify/postgres"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
	"github.com/data-insights-ai/aiyori/internal/outbox"
	"github.com/data-insights-ai/aiyori/internal/realtime"

	chathttp "github.com/data-insights-ai/aiyori/internal/chat/httpapi"
)

// apiCores are chat and notify as the api built them.
type apiCores struct {
	chatStore     *chatpostgres.Store
	chatParts     module.ChatParts
	notifications *notify.Service
	notifyParts   module.NotifyParts
}

// chatAndNotify builds chat on pool and Redis, its presence and heads on
// the realtime server rt (which it gives rt), and notify, which tells of
// presence. Who appears offline and do not disturb come from notify's
// parts once they are built.
func (cfg serveConfig) chatAndNotify(
	pool *pgxbackend.Pool, events *outbox.Writer, redis goredis.UniversalClient, rt *realtime.Server,
	identityParts module.IdentityParts, audits *audit.Service, blobs storage.Storage, logger *slog.Logger,
) apiCores {
	chatStore := chatpostgres.NewStore(pool, events, chatpostgres.WithSearchTimeout(cfg.searchTimeout), chatpostgres.WithSecrets(cfg.kek))
	var chatParts module.ChatParts
	var notifyParts module.NotifyParts
	rt.States = chatredis.NewStates(redis, chatredis.Prefix)
	chatOpts := chatOptions(redis, rt,
		realtime.Appearance{Preferences: func() *preferences.Service { return notifyParts.Preferences }},
		realtime.Availability{Service: func() *availability.Service { return notifyParts.Availability }})
	chatOpts.Core = append(chatOpts.Core,
		chat.WithWorkspace(rt.Identities), chat.WithAuthors(identityParts.People), chat.WithAudit(audits), chat.WithLogger(logger))
	if cfg.storage.Quota != nil { // a config built without LoadStorage keeps the defaults
		chatOpts.Files = append(chatOpts.Files, cfg.storage.Quota)
	}
	chatOpts.Search = []search.Option{search.WithNames(identityParts.People), search.WithMaxSearches(cfg.maxSearches), search.WithTextsTimeout(cfg.searchTimeout)}
	rt.Chats, chatParts = cores.Chat(chatStore, rt.Identities, blobs, chatOpts)
	rt.Presence, rt.Heads = chatParts.Presence, chatParts.Changes.HeadTopics
	notifyStore := notifypostgres.NewStore(pool, events)
	notifications := cores.Notify(notifyStore,
		cores.Conversations{Chats: rt.Chats, Channels: chatParts.Channels, Reading: chatParts.Reading, Accounts: rt.Identities},
		notify.WithPresenceNews(rt.Presence.AppearanceChanged), notify.WithToolReadings(identityParts.OAuth))
	notifyParts = module.NewNotifyParts(notifications, notifyStore)
	return apiCores{chatStore: chatStore, chatParts: chatParts, notifications: notifications, notifyParts: notifyParts}
}

// identityOptions connect identity to the realtime server (ending and
// renewing connections, reading channels), the audit log, the avatars'
// storage and the sign-in start limits.
func identityOptions(infra kitapp.Infrastructure, rt *realtime.Server, audits *audit.Service, blobs storage.Storage) []identity.Option {
	return []identity.Option{
		identity.WithAccessEnded(rt.Disconnect),
		identity.WithKeyRevoked(rt.Reconnect),
		identity.WithSessionsEnded(rt.Reconnect),
		identity.WithChannels(cores.ReadableChannels{Chats: func() *chat.Service { return rt.Chats }}),
		identity.WithAudit(audits),
		identity.WithAvatars(blobs),
		identity.WithStartLimits(
			kitratelimit.KeyedLimiter(infra, cores.StartPrefixLimiter),
			kitratelimit.KeyedLimiter(infra, cores.StartBackstopLimiter),
		),
	}
}

// withCores completes the modules' infrastructure with the configuration
// and the cores m holds. Its callbacks read m when they are called, after
// buildFeatures and compliance filled it in.
func (cfg serveConfig) withCores(core module.Core, m *modules) module.Core {
	core.PublicURL, core.RunRetention = cfg.publicURL, cfg.retention.RunRetention
	core.AIKeys, core.Secrets, core.SecretOf = cfg.aiKeysKEK, cfg.kek, cfg.secretOf
	core.Message, core.InviteResult = chathttp.ToMessage, identityhttp.ToInviteResult
	core.SlashCommands = func() []module.SlashCommands { return commandSources(m.features, core.On) }
	core.AssistantTools = func() []module.AssistantTools { return toolSources(m.features, core.On) }
	// on reads core when asked, as the slots above do: its switches are
	// set after.
	core.RunCosts = runCosts{built: &m.features, on: func(name string) bool { return core.On(name) }}
	core.Trust = trustPolicy{built: &m.features, on: func(name string) bool { return core.On(name) }}
	core.Upkeep = upkeep{built: &m.features, on: func(name string) bool { return core.On(name) }}
	core.Agents = hostedAgents{built: &m.features, on: func(name string) bool { return core.On(name) }}
	core.Webhooks = webhooks{built: &m.features}
	core.Copies = copies{built: &m.features}
	core.Systems = systems{built: &m.features}
	core.Skills = func() module.Skills { return skillsOf(m.features) }
	core.Builtins = func() []module.Builtin { return builtinsOf(m.features) }
	m.chatParts.Search.SetTexts(func() []search.Texts { return textsOf(m.features, core.On) })
	core.Held = func() []module.Held { return heldOf(m.features) }
	core.LiveBlocks = func() []module.OfferedLiveBlock { return liveBlocksOf(m.features, core.On) }
	m.notifyParts.Waiting.SetSources(func() []waiting.Source { return proposalSources(m.features, core.On) })
	core.Identity, core.IdentityParts = m.identities, m.identityParts
	core.Chat, core.ChatParts = m.chats, m.chatParts
	core.Audit, core.Notify, core.NotifyParts = m.audits, m.notifications, m.notifyParts
	core.NotificationSettings = notifyhttp.Settings(m.notifyParts.Preferences)
	core.SignIns = identityhttp.SignIns{}
	core.EraseVisitor = func(ctx context.Context, id uuid.UUID) error { return m.compliance.EraseVisitor(ctx, id) }
	return core
}

// identityPartOptions are the options of identity's parts: sign-on, the
// avatars sign-on brings, the limit of members' invitations, and the MCP
// clients' authorization server.
func identityPartOptions(infra kitapp.Infrastructure, signOn []signon.Option, client *egress.Client, logger *slog.Logger) cores.IdentityOptions {
	return cores.IdentityOptions{
		SignOn:      signOn,
		Pictures:    []pictures.Option{pictures.WithMaxAvatarDownloads(settings.MaxOpenAvatars), pictures.WithSignOnPictures(cores.FetchPicture(client), logger)},
		Invitations: []invitations.Option{invitations.WithMemberLimit(kitratelimit.KeyedLimiter(infra, cores.MemberInviteLimiter))},
		OAuth:       oauthOptions(infra, client),
	}
}

// oauthOptions connect the MCP clients' authorization server (docs/explanation/mcp-oauth.md)
// to the egress client for Client ID Metadata Documents, the registration
// limits and their metric, and the limit of a tool's requests to its owner.
func oauthOptions(infra kitapp.Infrastructure, client *egress.Client) []oauth.Option {
	return []oauth.Option{
		oauth.WithMetadataDocuments(oauthserver.WithMetadataDocuments(client.ClientMetadata())),
		oauth.WithRegistrationLimits(kitratelimit.KeyedLimiter(infra, cores.OAuthRegistrationPrefixLimiter),
			kitratelimit.KeyedLimiter(infra, cores.OAuthRegistrationLimiter)),
		oauth.WithRegistered(cores.OAuthRegistrations().Inc),
		oauth.WithOwnerRequestLimit(kitratelimit.KeyedLimiter(infra, cores.OwnerRequestLimiter)),
	}
}
