// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// AccessChanged implements invocations.Store: agent_access.changed on the
// conversation's topic, for everyone who reads it.
func (s *Store) AccessChanged(ctx context.Context, channel uuid.UUID) error {
	payload, err := json.Marshal(struct {
		Type      string    `json:"type"`
		ChannelID uuid.UUID `json:"channelId"`
	}{invocations.EventAccessChanged, channel})
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return s.write(ctx, outbox.Live(chat.ChannelTopic(channel), invocations.EventAccessChanged, payload))
}

// SettingsChanged implements invocations.Store: agent_settings.changed on
// the topic everyone signed in follows.
func (s *Store) SettingsChanged(ctx context.Context) error {
	payload, err := json.Marshal(struct {
		Type string `json:"type"`
	}{invocations.EventSettingsChanged})
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return s.write(ctx, outbox.Live(identity.DirectoryTopic, invocations.EventSettingsChanged, payload))
}

// RuntimeChanged implements invocations.Store: agent_runtime.changed of
// the agent on the topic everyone signed in follows.
func (s *Store) RuntimeChanged(ctx context.Context, agent uuid.UUID) error {
	payload, err := json.Marshal(struct {
		Type   string    `json:"type"`
		UserID uuid.UUID `json:"userId"`
	}{invocations.EventRuntimeChanged, agent})
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return s.write(ctx, outbox.Live(identity.DirectoryTopic, invocations.EventRuntimeChanged, payload))
}

// write writes m with the change's transaction, which wakes the relay
// once it commits.
func (s *Store) write(ctx context.Context, m outbox.Entry) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("invocations/postgres: an event outside InTx")
	}
	if s.events == nil {
		return errors.New("invocations/postgres: built without the outbox")
	}
	if err := s.events.Write(ctx, m); err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}
