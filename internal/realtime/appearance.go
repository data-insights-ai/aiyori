// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package realtime is the api's realtime node. The chat and identity
// services write events into the outbox in the transaction of a change;
// the relay hands them to Publisher, which publishes them on the
// Centrifuge node. Browsers connect with a token from getRealtimeToken and
// may subscribe only where subscribeRule allows. Clients never publish.
// Typing and presence skip the outbox: LivePublisher (presence.go) sends
// them at once.
package realtime

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify/availability"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// Appearance is notify's setting to appear offline, for chat's presence.
// Chat is built before notify, which needs it, so it asks for the service
// when it is used.
type Appearance struct{ Preferences func() *preferences.Service }

// AppearingOffline implements presence.Appearance.
func (a Appearance) AppearingOffline(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return a.Preferences().AppearingOffline(ctx, ids)
}

// Availability is notify's do not disturb, for chat's presence states;
// built after chat like Appearance.
type Availability struct{ Service func() *availability.Service }

// DoNotDisturb implements presence.DoNotDisturb.
func (a Availability) DoNotDisturb(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return a.Service().DoNotDisturb(ctx, ids)
}
