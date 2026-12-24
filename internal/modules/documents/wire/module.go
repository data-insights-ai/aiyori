// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the documents module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on its store,
// chat, identity and the audit log, and returns its operations, its
// personal data, the port by which chat keeps a document's message and what
// the search finds of them, in the api and in the work role.
// Only the module list in internal/app imports it.
package wire

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/tools"
)

// Name is the module's name: its schema and fragment.
const Name = documents.ModuleName

// Module is the documents, on the module's schema.
func Module() module.Module {
	return On(func(core module.Core) documents.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes its
// in-memory one.
func On(newStore func(module.Core) documents.Store) module.Module {
	return module.Module{
		Name:     Name,
		MCPTools: httpapi.MCPTools(),
		Schema:   &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Limits:   []module.Limit{{Name: documents.CommitLimiter, Count: documents.CommitsPerMinute, Window: time.Minute}},
		Configure: func(env *module.Env) module.Build {
			ceilings := ceilingsOf(env)
			return func(core module.Core) (module.Provides, error) { return build(core, newStore(core), ceilings) }
		},
		// Assistants' runs in the work role search the documents.
		Work: func(*module.Env) module.WorkBuild {
			return func(core module.Core) (module.Work, error) {
				return module.Work{Texts: documents.NewService(newStore(core), chatsOf(core), core.Accounts(), core.Audit, documents.WithLogger(core.Logger))}, nil
			}
		},
	}
}

// ceilingsOf reads the operator's ceilings (docs/reference/configuration.md).
func ceilingsOf(env *module.Env) documents.Limits {
	d := documents.DefaultCeilings
	c := documents.Limits{
		PerConversation: env.PositiveInt("DOCUMENTS_MAX_PER_CONVERSATION", d.PerConversation),
		Blocks:          env.PositiveInt("DOCUMENTS_MAX_BLOCKS", d.Blocks),
		StateBytes:      env.PositiveInt("DOCUMENTS_MAX_STATE_BYTES", d.StateBytes),
		CommitBytes:     env.PositiveInt("DOCUMENTS_MAX_COMMIT_BYTES", d.CommitBytes),
	}
	if err := c.CheckCeilings(); err != nil {
		env.Fail(err)
	}
	return c
}

func build(core module.Core, store documents.Store, ceilings documents.Limits) (module.Provides, error) {
	opts := []documents.Option{
		documents.WithCeilings(ceilings), documents.WithLogger(core.Logger), documents.WithLiveBlocks(documents.NewLiveBlocks(core.LiveBlocks)),
	}
	if core.Identity != nil {
		opts = append(opts, documents.WithLanguage(func(ctx context.Context) (string, error) {
			w, err := core.Identity.Workspace(ctx)
			return w.DefaultLanguage, err
		}))
	}
	limiter, err := core.LimiterOf(documents.CommitLimiter)
	if err != nil {
		return module.Provides{}, err
	}
	if limiter != nil { // a nil module.Limiter would be a limiter that is set
		opts = append(opts, documents.WithLimiter(limiter))
	}
	if core.ChatParts.Records != nil {
		opts = append(opts, documents.WithRecords(core.ChatParts.Records))
	}
	if core.Identity != nil && core.Identity.Demo() {
		opts = append(opts, documents.WithDemo())
	}
	service := documents.NewService(store, chatsOf(core), core.Accounts(), core.Audit, opts...)
	core.Background("document-versions", module.Round(core.Logger, "document versions round", documents.SaveEvery, service.SaveVersions))
	core.Background("document-words", module.Round(core.Logger, "document words round", documents.IndexEvery, service.IndexTexts))
	handlers := httpapi.NewHandlers(service)
	return module.Provides{
		API:            api.DocumentsPart{DocumentsOperations: handlers},
		Proposals:      handlers.Proposals(),
		AssistantTools: tools.Source{Service: service, Accounts: core.Accounts()},
		Status:         httpapi.Status,
		Types:          httpapi.Types,
		Type:           httpapi.Type,
		Detail:         httpapi.Detail,
		Personal:       httpapi.Personal(service, core.Logger, erasuresOf(core)),
		Held:           httpapi.NewHeld(service),
		Ports:          module.Ports{Attached: service},
		Texts:          service,
		// The workflows module starts the runs of its recordChanged trigger
		// on a version kept, and reads the document's title for them.
		Emits:  map[module.CoreEvent]string{documents.DocumentSaved: identity.ServerTopic},
		Offers: service,
	}, nil
}

// erasuresOf is identity's records service, which tells the retention sweep
// which accounts are erased; nil without it, and the sweep then fails
// rather than keep the names of erased accounts unnoticed.
func erasuresOf(core module.Core) identity.Erasures {
	if core.IdentityParts.Records == nil {
		return nil
	}
	return core.IdentityParts.Records
}

// chats is chat's core with the parts that post and tell: the module's
// documents.Chat port.
type chats struct {
	core     *chat.Service
	channels *channels.Service
	messages *messages.Service
	presence *presence.Service
}

func chatsOf(core module.Core) chats {
	return chats{core.Chat, core.ChatParts.Channels, core.ChatParts.Messages, core.ChatParts.Presence}
}

func (c chats) DocumentsChannel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	return c.core.DocumentsChannel(ctx, id)
}

func (c chats) DocumentChannel(ctx context.Context, messageID uuid.UUID) (chat.ChannelView, error) {
	return c.core.DocumentChannel(ctx, messageID)
}

func (c chats) MyChannels(ctx context.Context, after uuid.UUID, limit int, readableBy *uuid.UUID) (chat.Page[chat.ChannelView], error) {
	return c.channels.MyChannels(ctx, after, limit, readableBy)
}

func (c chats) Autonomy(ctx context.Context, channelID uuid.UUID) (identity.Autonomy, error) {
	return c.core.Autonomy(ctx, channelID)
}

func (c chats) CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error {
	return c.messages.CanPost(ctx, channelID, in)
}

func (c chats) Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	return c.messages.Post(ctx, channelID, in)
}

func (c chats) Seal(ctx context.Context, channelID uuid.UUID, epoch int64, store func(ctx context.Context, generation int32) error) error {
	return c.messages.Seal(ctx, channelID, epoch, store)
}

func (c chats) MessagesByID(ctx context.Context, ids []uuid.UUID) ([]chat.MessageView, []uuid.UUID, error) {
	return c.core.MessagesByID(ctx, ids)
}

func (c chats) MentionWithin(ctx context.Context, messageID, by uuid.UUID, tokens string) error {
	return c.messages.MentionWithin(ctx, messageID, by, tokens)
}

func (c chats) Remove(ctx context.Context, messageID uuid.UUID) error {
	return c.messages.Remove(ctx, messageID)
}

func (c chats) Tell(ctx context.Context, channelID uuid.UUID, key string, every time.Duration, payload []byte) error {
	return c.presence.Tell(ctx, channelID, key, every, payload)
}
