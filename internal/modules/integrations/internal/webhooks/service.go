// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package webhooks holds the channels' webhooks: incoming ones that post
// what an outside service sends, outgoing ones that deliver a channel's
// messages to an outside service, the delivery worker that signs, sends
// and retries them, and the answers of action URLs to buttons and forms.
package webhooks

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// Creators give the roles of those of the webhooks' creators whose
// accounts are enabled; identity.Service.RolesOf answers it.
type Creators interface {
	RolesOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Role, error)
}

// Members lists a conversation's members without a caller, for the
// service accounts a new message may reach; chat's changes.Service
// answers it.
type Members interface {
	Members(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
}

// Service manages, receives and delivers webhooks on the module's core
// and the ports it was built on.
type Service struct {
	*integrations.Service
	integrations.Ports
	creators Creators
	members  Members
}

// NewService returns the webhooks on the module's core; creators are
// asked by the round that pauses the webhooks of creators without access
// (PauseOrphaned), members for the service accounts a message reaches
// (accountsReached).
func NewService(core *integrations.Service, creators Creators, members Members) *Service {
	return &Service{Service: core, Ports: core.Ports(), creators: creators, members: members}
}
