// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/outbox"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// userOf is the account an event names.
func userOf(e outbox.Entry) (uuid.UUID, error) {
	var ids struct {
		UserID uuid.UUID `json:"userId"`
	}
	if err := json.Unmarshal(e.Payload, &ids); err != nil || ids.UserID == (uuid.UUID{}) {
		return uuid.UUID{}, fmt.Errorf("realtime: %s without userId: %w", e.MessageType, err)
	}
	return ids.UserID, nil
}

// account joins a new account to the default channels, ends what a
// disabled one observed and tells the direct conversations of a disabled
// or enabled one.
func (p Publisher) account(ctx context.Context, e outbox.Entry) error {
	then := p.Joined
	switch e.MessageType {
	case string(identity.AccountDisabled):
		then = p.Disabled
	case string(identity.AccountEnabled):
		then = p.Enabled
	}
	if then == nil {
		return nil
	}
	id, err := userOf(e)
	if err != nil {
		return err
	}
	return then(ctx, id)
}

// reconnect reconnects the account of a role.changed, and the guest of a
// member.added; another member added subscribes to the channel as it
// hears of it. A member.added that names nobody (retention's new owners)
// reconnects no one.
func (p Publisher) reconnect(ctx context.Context, e outbox.Entry) error {
	if p.Reconnect == nil {
		return nil
	}
	id, err := userOf(e)
	if e.MessageType == string(identity.RoleChanged) && err != nil {
		return err
	}
	if e.MessageType != string(identity.RoleChanged) {
		if err != nil || p.Guests == nil {
			return nil // nobody named, or no guests to tell
		}
		guests, err := p.Guests(ctx, []uuid.UUID{id})
		if err != nil || len(guests) == 0 {
			return err
		}
	}
	p.Reconnect(ctx, id)
	return nil
}
