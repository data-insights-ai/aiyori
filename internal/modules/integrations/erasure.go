// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// RemoveWebhooksOf deletes the webhooks a deleted account created, as
// DeleteWebhook does: each with its delivery log, its account leaves the
// channel and is disabled, its messages stay; a service account's webhook
// goes alone. Slash commands are the workspace's and stay. It checks no
// caller; the asking module does (docs/adr/0016-retention-and-personal-data.md).
func (s *Service) RemoveWebhooksOf(ctx context.Context, creatorID uuid.UUID) error {
	hooks, err := s.p.Store.WebhooksCreatedBy(ctx, creatorID)
	if err != nil {
		return err
	}
	var errs []error
	for _, i := range hooks {
		if i.Kind == KindAccount {
			// A service account's webhook goes alone: the account is
			// identity's, which disables a person's accounts with them.
			if err := s.p.Store.DeleteIntegration(ctx, i.ID); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
			s.RecordIntegration(ctx, audit.WebhookDeleted, i)
			continue
		}
		if err := s.Delete(ctx, WebhooksEvent(i.ChannelID), i.ID); err != nil {
			return err
		}
		if err := s.p.Chat.DropMember(ctx, i.ChannelID, i.AccountID); err != nil && !errors.Is(err, chat.ErrNotFound) {
			errs = append(errs, err)
		}
		if err := s.p.Accounts.DisableIntegrationAccount(ctx, i.AccountID); err != nil {
			errs = append(errs, fmt.Errorf("disable the integration's account: %w", err))
		}
		s.RecordIntegration(ctx, audit.WebhookDeleted, i)
	}
	return errors.Join(errs...)
}

// AccountWebhooksCreatedBy lists the service accounts' webhooks a person
// set, for their export. It checks no caller; the asking module does.
func (s *Service) AccountWebhooksCreatedBy(ctx context.Context, creatorID uuid.UUID) ([]Integration, error) {
	hooks, err := s.p.Store.WebhooksCreatedBy(ctx, creatorID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(hooks, func(i Integration) bool { return i.Kind != KindAccount }), nil
}
