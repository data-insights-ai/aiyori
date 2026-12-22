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
// goes alone. Slash commands are the workspace's and stay, and so does a
// webhook the upgrade copied, which its workflow keeps. It checks no
// caller; the asking module does (docs/adr/0016-retention-and-personal-data.md).
func (s *Service) RemoveWebhooksOf(ctx context.Context, creatorID uuid.UUID) error {
	hooks, err := s.p.Store.WebhooksCreatedBy(ctx, creatorID)
	if err != nil {
		return err
	}
	var errs []error
	for _, i := range hooks {
		if i.CopiedAt != nil {
			// The workflow's own row now: the workflows module pauses the
			// workflow for its erased owner and sets the row as it is.
			continue
		}
		if i.Kind == KindAccount {
			// A service account's webhook goes alone: the account is
			// identity's, which disables a person's accounts with them.
			// Without it the account's runtime is none (ADR 0040): its
			// open calls without membership close and everyone's badges
			// refetch.
			err := s.Emit(ctx, RuntimeEvent(i.AccountID), func(ctx context.Context, tx Store) error {
				return tx.DeleteIntegration(ctx, i.ID)
			})
			if err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
			if err := s.p.Invocations.Unreachable(ctx, i.AccountID); err != nil {
				errs = append(errs, err)
			}
			s.RecordIntegration(ctx, audit.WebhookDeleted, i)
			continue
		}
		left, err := s.removeChannelWebhook(ctx, i)
		if err != nil {
			return err
		}
		errs = append(errs, left)
	}
	return errors.Join(errs...)
}

// removeChannelWebhook deletes a channel's webhook i; its account leaves the
// channel and is disabled, and what of that failed is left. One the upgrade
// copied since it was read stays, as in RemoveWebhooksOf.
func (s *Service) removeChannelWebhook(ctx context.Context, i Integration) (left, err error) {
	err = s.Delete(ctx, WebhooksEvent(i.ChannelID), i)
	if errors.Is(err, ErrCopied) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var errs []error
	if err := s.p.Chat.DropMember(ctx, i.ChannelID, i.AccountID); err != nil && !errors.Is(err, chat.ErrNotFound) {
		errs = append(errs, err)
	}
	if err := s.p.Accounts.DisableIntegrationAccount(ctx, i.AccountID); err != nil {
		errs = append(errs, fmt.Errorf("disable the integration's account: %w", err))
	}
	s.RecordIntegration(ctx, audit.WebhookDeleted, i)
	return errors.Join(errs...), nil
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
