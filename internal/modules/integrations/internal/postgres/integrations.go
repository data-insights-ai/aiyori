// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/postgres/gen"
)

func toIntegration(r gen.IntegrationsIntegration) integrations.Integration {
	return integrations.Integration{
		ID: r.ID, Kind: integrations.Kind(r.Kind), Name: r.Name, ChannelID: maybe.Value(r.ChannelID), AccountID: r.AccountID,
		URL: maybe.Value(r.Url), TriggerWords: r.TriggerWords, Description: r.Description, ArgumentHint: r.ArgumentHint,
		Visibility: module.SlashVisibility(maybe.Value(r.Visibility)), TokenHash: r.TokenHash, SecretSalt: r.SecretSalt,
		Privileged: r.Privileged, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, Overrides: r.Overrides, PausedAt: r.PausedAt, PauseNotified: r.PausedNotified,
		Bearer:     r.Bearer,
		WorkflowID: maybe.Value(r.WorkflowID), Generation: int(r.Generation.Int32), CopiedAt: r.CopiedAt,
		CopiedVisibility: module.SlashVisibility(maybe.Value(r.CopiedVisibility)),
	}
}

func toIntegrations(rows []gen.IntegrationsIntegration, err error) ([]integrations.Integration, error) {
	if err != nil {
		return nil, err
	}
	out := make([]integrations.Integration, len(rows))
	for i, r := range rows {
		out[i] = toIntegration(r)
	}
	return out, nil
}

func words(w []string) []string {
	if w == nil {
		return []string{}
	}
	return w
}

// InsertIntegration implements integrations.Store.
func (s *Store) InsertIntegration(ctx context.Context, i integrations.Integration) error {
	return mapErr(s.q(ctx).InsertIntegration(ctx, gen.InsertIntegrationParams{
		ID: i.ID, Kind: string(i.Kind), Name: i.Name, ChannelID: ptr(i.ChannelID), AccountID: i.AccountID,
		Url: ptr(i.URL), TriggerWords: words(i.TriggerWords), Description: i.Description, ArgumentHint: i.ArgumentHint,
		Visibility: ptr(string(i.Visibility)), TokenHash: i.TokenHash, SecretSalt: i.SecretSalt,
		Privileged: i.Privileged, CreatedBy: i.CreatedBy, CreatedAt: i.CreatedAt, Overrides: i.Overrides, Bearer: i.Bearer,
	}))
}

// IntegrationByID implements integrations.Store.
func (s *Store) IntegrationByID(ctx context.Context, id uuid.UUID) (integrations.Integration, error) {
	r, err := s.q(ctx).IntegrationByID(ctx, id)
	if err != nil {
		return integrations.Integration{}, mapErr(err)
	}
	return toIntegration(r), nil
}

// IntegrationsOfChannel implements integrations.Store.
func (s *Store) IntegrationsOfChannel(ctx context.Context, channelID uuid.UUID) ([]integrations.Integration, error) {
	return toIntegrations(s.q(ctx).IntegrationsOfChannel(ctx, &channelID))
}

// OutgoingOfChannel implements integrations.Store.
func (s *Store) OutgoingOfChannel(ctx context.Context, channelID uuid.UUID) ([]integrations.Integration, error) {
	return toIntegrations(s.q(ctx).OutgoingOfChannel(ctx, &channelID))
}

// Commands implements integrations.Store.
func (s *Store) Commands(ctx context.Context) ([]integrations.Integration, error) {
	return toIntegrations(s.q(ctx).Commands(ctx))
}

// CommandByName implements integrations.Store.
func (s *Store) CommandByName(ctx context.Context, name string) (integrations.Integration, error) {
	r, err := s.q(ctx).CommandByName(ctx, name)
	if err != nil {
		return integrations.Integration{}, mapErr(err)
	}
	return toIntegration(r), nil
}

// UpdateIntegration implements integrations.Store.
func (s *Store) UpdateIntegration(ctx context.Context, i integrations.Integration) error {
	return one(s.q(ctx).UpdateIntegration(ctx, gen.UpdateIntegrationParams{
		ID: i.ID, Url: ptr(i.URL), TriggerWords: words(i.TriggerWords), Description: i.Description,
		ArgumentHint: i.ArgumentHint, Visibility: ptr(string(i.Visibility)), Privileged: i.Privileged, Overrides: i.Overrides, Bearer: i.Bearer,
	}))
}

// UpdateSecret implements integrations.Store.
func (s *Store) UpdateSecret(ctx context.Context, id uuid.UUID, tokenHash, salt []byte) error {
	return one(s.q(ctx).UpdateIntegrationSecret(ctx, gen.UpdateIntegrationSecretParams{ID: id, TokenHash: tokenHash, SecretSalt: salt}))
}

// DeleteIntegration implements integrations.Store.
func (s *Store) DeleteIntegration(ctx context.Context, id uuid.UUID) error {
	return one(s.q(ctx).DeleteIntegration(ctx, id))
}

// IsIntegrationAccount implements integrations.Store.
func (s *Store) IsIntegrationAccount(ctx context.Context, accountID uuid.UUID) (bool, error) {
	return s.q(ctx).IsIntegrationAccount(ctx, accountID)
}

// IntegrationAccountsAmong implements integrations.Store.
func (s *Store) IntegrationAccountsAmong(ctx context.Context, accountIDs []uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).IntegrationAccountsAmong(ctx, accountIDs)
}

// AccountWebhooksOf implements integrations.Store.
func (s *Store) AccountWebhooksOf(ctx context.Context, accountIDs []uuid.UUID) ([]integrations.Integration, error) {
	return toIntegrations(s.q(ctx).AccountWebhooksOf(ctx, accountIDs))
}

// WebhooksCreatedBy implements integrations.Store.
func (s *Store) WebhooksCreatedBy(ctx context.Context, creatorID uuid.UUID) ([]integrations.Integration, error) {
	return toIntegrations(s.q(ctx).WebhooksCreatedBy(ctx, creatorID))
}

// WorkingWebhooks implements integrations.Store.
func (s *Store) WorkingWebhooks(ctx context.Context) ([]integrations.Integration, error) {
	return toIntegrations(s.q(ctx).WorkingWebhooks(ctx))
}

// PauseWebhook implements integrations.Store.
func (s *Store) PauseWebhook(ctx context.Context, id uuid.UUID, at time.Time, notified []uuid.UUID, creator uuid.UUID) (bool, error) {
	if notified == nil {
		notified = []uuid.UUID{} // the column is NOT NULL
	}
	rows, err := s.q(ctx).PauseWebhook(ctx, gen.PauseWebhookParams{ID: id, PausedAt: &at, PausedNotified: notified, CreatedBy: creator})
	return rows > 0, mapErr(err)
}

// AccountWebhooks implements integrations.Store.
func (s *Store) AccountWebhooks(ctx context.Context) ([]integrations.Integration, error) {
	return toIntegrations(s.q(ctx).AccountWebhooks(ctx))
}

// AccountWebhookOf implements integrations.Store.
func (s *Store) AccountWebhookOf(ctx context.Context, accountID uuid.UUID) (integrations.Integration, error) {
	r, err := s.q(ctx).AccountWebhookOf(ctx, accountID)
	if err != nil {
		return integrations.Integration{}, mapErr(err)
	}
	return toIntegration(r), nil
}

// Uncopied implements integrations.Store.
func (s *Store) Uncopied(ctx context.Context, after uuid.UUID, limit int) ([]integrations.Integration, error) {
	return toIntegrations(s.q(ctx).Uncopied(ctx, gen.UncopiedParams{ID: after, Limit: safecast.IntToInt32(limit)}))
}

// CopiedSources implements integrations.Store.
func (s *Store) CopiedSources(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).CopiedSources(ctx, gen.CopiedSourcesParams{ID: after, Limit: safecast.IntToInt32(limit)})
}

// PauseCopied implements integrations.Store.
func (s *Store) PauseCopied(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.q(ctx).PauseCopied(ctx, gen.PauseCopiedParams{ID: id, At: &at})
}

// RetireCopiedCommand implements integrations.Store.
func (s *Store) RetireCopiedCommand(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.q(ctx).RetireCopiedCommand(ctx, gen.RetireCopiedCommandParams{ID: id, At: &at})
}

// LockUncopied implements integrations.Store.
func (s *Store) LockUncopied(ctx context.Context, id uuid.UUID) error {
	copied, err := s.q(ctx).LockUncopied(ctx, id)
	if err != nil {
		return mapErr(err)
	}
	if copied {
		return integrations.ErrCopied
	}
	return nil
}

// MarkCopiedAsRead implements integrations.Store.
func (s *Store) MarkCopiedAsRead(ctx context.Context, i integrations.Integration, at time.Time) (bool, error) {
	n, err := s.q(ctx).MarkCopiedAsRead(ctx, gen.MarkCopiedAsReadParams{
		At: &at, ID: i.ID, Url: maybe.Of(i.URL), TriggerWords: words(i.TriggerWords), Description: i.Description,
		ArgumentHint: i.ArgumentHint, Visibility: maybe.Of(string(i.Visibility)), Overrides: i.Overrides, Privileged: i.Privileged,
		PausedAt: i.PausedAt, CreatedBy: i.CreatedBy,
	})
	return n == 1, err
}

// ResumeCopied implements integrations.Store.
func (s *Store) ResumeCopied(ctx context.Context, id, by uuid.UUID, mayReachInternal bool, at time.Time) (integrations.EndedPause, error) {
	rows, err := s.q(ctx).ResumeCopied(ctx, gen.ResumeCopiedParams{ID: id, ResumedBy: by, MayReachInternal: mayReachInternal, At: at})
	if err != nil || len(rows) == 0 || rows[0].Kind == string(integrations.KindCommand) {
		return integrations.EndedPause{}, err
	}
	return integrations.EndedPause{At: rows[0].EndedPause, Told: rows[0].EndedNotified}, nil
}

// RestoreCopiedCommand implements integrations.Store.
func (s *Store) RestoreCopiedCommand(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).RestoreCopiedCommand(ctx, id)
}
