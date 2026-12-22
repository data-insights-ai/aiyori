// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the groups module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on its store
// and identity's directory and returns what the module provides to the
// core: its operations, its personal data and chat's Groups port. Only the
// module list in internal/app imports it.
package wire

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/claims"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/internal/postgres"
)

// Name is the module's name: its schema and fragment.
const Name = groups.ModuleName

// sweepEvery is how often those are looked for whom a group brought into a
// channel that follows it no more (Service.Sweep): only work an earlier
// release lost leaves any.
const sweepEvery = 15 * time.Minute

// Module is the user groups, on the module's schema.
func Module() module.Module {
	return On(func(core module.Core) groups.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes its
// fake, Module the schema.
func On(newStore func(module.Core) groups.Store) module.Module {
	build := func(core module.Core) (module.Provides, error) {
		service := groups.NewService(groups.Ports{Store: newStore(core), People: core.Identity, Workspace: core.Identity, Audit: core.Audit,
			Providers: providers(core), Channels: channels(core)})
		claimed := claims.New(service)
		claimsPort := switchedClaims{on: func() bool { return core.On(Name) }, claims: claimed}
		if core.Background != nil {
			core.Background("group-leavers", module.Round(core.Logger, "group leavers round", sweepEvery, service.Sweep))
		}
		follow := hear(func(ctx context.Context, e memberEvent) error { return service.Follow(ctx, e.GroupID, e.UserID) })
		recheck := hear(func(ctx context.Context, e memberEvent) error { return service.Recheck(ctx, e.GroupID) })
		linker := hear(func(ctx context.Context, e memberEvent) error {
			return service.RecheckLinker(ctx, e.UserID, e.ChannelID)
		})
		return module.Provides{
			API:      api.GroupsPart{GroupsOperations: httpapi.NewHandlers(service, claimed)},
			Personal: httpapi.Personal(service),
			Ports:    module.Ports{Groups: service, GroupClaims: claimsPort},
			// A member's change reaches the linked channels through the
			// module's own queue: durably, at least once, after the commit.
			// A group's change, a member leaving a channel and a disabled
			// account may take the right a link was made under (docs/explanation/user-groups.md).
			Emits: map[module.CoreEvent]string{groups.EventMemberAdded: "user", groups.EventMemberRemoved: "user", groups.EventUpdated: identity.DirectoryTopic},
			Hears: map[module.CoreEvent]module.Hear{
				groups.EventMemberAdded: follow, groups.EventMemberRemoved: follow, groups.EventUpdated: recheck,
				module.CoreEvent(chat.MemberRemoved): linker, module.CoreEvent(identity.AccountDisabled): linker,
			},
			// The scim module manages a provider's groups through it.
			Offers: service,
		}, nil
	}
	return module.Module{
		Name:      Name,
		Schema:    &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Configure: func(*module.Env) module.Build { return build },
	}
}

// memberEvent is the payload of the events the module hears: a group's
// (EventMemberAdded, EventMemberRemoved, EventUpdated), chat's
// member.removed and identity's account.disabled.
type memberEvent struct {
	GroupID   uuid.UUID `json:"groupId"`
	UserID    uuid.UUID `json:"userId"`
	ChannelID uuid.UUID `json:"channelId"`
}

// hear decodes an event's payload for fn.
func hear(fn func(context.Context, memberEvent) error) module.Hear {
	return func(ctx context.Context, payload []byte) error {
		var e memberEvent
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("groups: an event: %w", err)
		}
		return fn(ctx, e)
	}
}

// channels is chat's linked groups; none in a core built without chat's
// parts.
func channels(core module.Core) groups.Channels {
	if core.ChatParts.GroupLinks == nil {
		return nil
	}
	return core.ChatParts.GroupLinks
}

// providers is identity's provisioning, which names the providers that
// manage groups; none in a core built without it.
func providers(core module.Core) groups.Providers {
	if core.IdentityParts.Provisioning == nil {
		return nil
	}
	return core.IdentityParts.Provisioning
}
