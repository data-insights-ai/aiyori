// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the emoji module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on its
// adapters, starts its purge and returns what the module provides to the
// core: its operations, its personal data, chat's EmojiNames port in the
// api and in the work role, and the service the imports module calls.
// Only the module list in internal/app imports it.
package wire

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/internal/postgres"
)

// Name is the module's name: its schema and fragment.
const Name = emoji.ModuleName

// The purge runs every purgeEvery and removes images no emoji names that
// are older than orphanAge, which keeps an add in progress safe.
const (
	purgeEvery = 10 * time.Minute
	orphanAge  = 24 * time.Hour
)

// Module is the custom emoji, in the module's schema.
func Module() module.Module {
	return On(func(core module.Core) emoji.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds for a role; wiretest
// passes its in-memory one.
func On(newStore func(module.Core) emoji.Store) module.Module {
	o := options{newStore: newStore}
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Configure: func(env *module.Env) module.Build {
			o.max, o.perPerson = env.PositiveInt("EMOJI_MAX", emoji.DefaultMax), env.PositiveInt("EMOJI_MAX_PER_PERSON", emoji.DefaultMaxPerPerson)
			return o.build
		},
		Work: func(*module.Env) module.WorkBuild { return o.work },
	}
}

// build keeps the images in the api's encrypted blob store, within chat's
// transfer slots, and purges what no emoji names in the background.
func (o options) build(core module.Core) (module.Provides, error) {
	service := emoji.NewService(emoji.Ports{
		Store: o.newStore(core), Blobs: core.Blobs, Chat: core.ChatParts.Files,
		Workspace: core.Identity, Audit: core.Audit, Detect: http.DetectContentType, Logger: core.Logger,
		Max: o.max, MaxPerPerson: o.perPerson,
	})
	if core.Background != nil {
		core.Background("emoji-purge", module.Cleanup(func(ctx context.Context) error {
			return module.Every(ctx, purgeEvery, func(ctx context.Context) { purge(ctx, core.Logger, service) })
		}))
	}
	return module.Provides{
		API:      api.EmojiPart{EmojiOperations: httpapi.NewHandlers(service)},
		Ports:    module.Ports{EmojiNames: service},
		Personal: httpapi.Personal(service),
		Offers:   service,
	}, nil
}

// work checks custom emoji in the work role, where assistants react with
// them; that role only reads them.
func (o options) work(core module.Core) (module.Work, error) {
	return module.Work{Ports: module.Ports{EmojiNames: emoji.NewService(emoji.Ports{Store: o.newStore(core)})}}, nil
}

// options are how the module is built.
type options struct {
	newStore       func(module.Core) emoji.Store
	max, perPerson int
}

// purge removes the orphaned images once and logs what it did.
func purge(ctx context.Context, logger *slog.Logger, service *emoji.Service) {
	removed, err := service.Purge(ctx, time.Now().Add(-orphanAge))
	switch {
	case err != nil && ctx.Err() == nil:
		logger.LogAttrs(ctx, slog.LevelError, "remove custom emoji images", slog.Any("error", err))
	case removed > 0:
		logger.LogAttrs(ctx, slog.LevelInfo, "removed custom emoji images", slog.Int("count", removed))
	}
}
