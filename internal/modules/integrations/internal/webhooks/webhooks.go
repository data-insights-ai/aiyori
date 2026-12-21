// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// maxPerChannel is how many webhooks a channel has at most, so no owner
// fills the delivery worker with webhooks of one channel.
const maxPerChannel = 20

// CreateWebhook creates an incoming or outgoing webhook for a channel the
// caller owns or, as admin, reads. Its account joins the channel. The
// returned secret is shown once. One an admin creates is privileged.
func (s *Service) CreateWebhook(ctx context.Context, channelID uuid.UUID, in integrations.NewWebhook) (integrations.Issued, error) {
	m, err := s.ManageChannel(ctx, channelID)
	if err != nil {
		return integrations.Issued{}, err
	}
	if m.Channel.Archived() {
		return integrations.Issued{}, fmt.Errorf("%w: the channel is archived", integrations.ErrConflict)
	}
	if hooks, err := s.Store.IntegrationsOfChannel(ctx, channelID); err != nil {
		return integrations.Issued{}, err
	} else if len(hooks) >= maxPerChannel {
		return integrations.Issued{}, fmt.Errorf("%w: a channel has at most %d webhooks", integrations.ErrConflict, maxPerChannel)
	}
	i, err := newWebhook(in)
	if err != nil {
		return integrations.Issued{}, err
	}
	i.Privileged = m.Caller.ActsAsAdmin()
	if i.URL != "" {
		if err := s.RefuseInDemo(urlUse(i.Kind)); err != nil {
			return integrations.Issued{}, err
		}
		if err := s.CheckTarget(ctx, "url", i.URL, i.Privileged); err != nil {
			return integrations.Issued{}, err
		}
	}
	account, err := s.Accounts.CreateIntegrationAccount(ctx, i.Name)
	if err != nil {
		return integrations.Issued{}, err
	}
	i.ID, i.ChannelID, i.AccountID, i.CreatedBy, i.CreatedAt = uuid.NewV7(), channelID, account.ID, m.Caller.UserID, s.Now()
	if _, err := s.ChangeBearer(ctx, &i, i.URL, in.BearerToken); err != nil {
		return integrations.Issued{}, errors.Join(err, s.DropAccount(ctx, i))
	}
	issued, err := s.storeWebhook(ctx, &i)
	if err != nil {
		return integrations.Issued{}, errors.Join(err, s.DropAccount(ctx, i))
	}
	s.RecordChange(ctx, audit.WebhookCreated, i, integrations.BearerOf(i))
	return issued, nil
}

// storeWebhook adds the account to the channel and stores the webhook.
func (s *Service) storeWebhook(ctx context.Context, i *integrations.Integration) (integrations.Issued, error) {
	if _, err := s.Chat.AddMember(ctx, i.ChannelID, i.AccountID); err != nil {
		return integrations.Issued{}, err
	}
	issued, err := s.Issue(i)
	if err != nil {
		return integrations.Issued{}, err
	}
	return issued, s.Insert(ctx, integrations.WebhooksEvent(i.ChannelID), *i)
}

func newWebhook(in integrations.NewWebhook) (integrations.Integration, error) {
	name, err := integrations.NormalizeText("name", in.Name, 1, 80)
	if err != nil {
		return integrations.Integration{}, err
	}
	i := integrations.Integration{Kind: in.Kind, Name: name}
	switch in.Kind {
	case integrations.KindIncoming:
		if len(in.TriggerWords) > 0 {
			return integrations.Integration{}, integrations.Invalid("triggerWords", "only for an outgoing webhook")
		}
		if in.URL != "" {
			if i.URL, err = integrations.CheckURL("url", in.URL); err != nil {
				return integrations.Integration{}, err
			}
		}
		i.Overrides = in.Overrides
	case integrations.KindOutgoing:
		if i.URL, err = integrations.CheckURL("url", in.URL); err != nil {
			return integrations.Integration{}, err
		}
		if i.TriggerWords, err = integrations.NormalizeTriggerWords(in.TriggerWords); err != nil {
			return integrations.Integration{}, err
		}
		if in.Overrides {
			return integrations.Integration{}, integrations.Invalid("allowOverrides", "only for an incoming webhook")
		}
	default:
		return integrations.Integration{}, integrations.Invalid("kind", "incoming or outgoing")
	}
	return i, nil
}

// Webhooks lists a channel's webhooks for its owners and admins.
func (s *Service) Webhooks(ctx context.Context, channelID uuid.UUID) ([]integrations.Integration, error) {
	if _, err := s.ManageChannel(ctx, channelID); err != nil {
		return nil, err
	}
	list, err := s.Store.IntegrationsOfChannel(ctx, channelID)
	// A copied webhook is listed with the channel's workflows (ADR 0037),
	// where it is changed.
	return slices.DeleteFunc(list, func(i integrations.Integration) bool { return i.CopiedAt != nil }), err
}

// webhook loads a webhook whose channel the caller manages; anything else
// is ErrNotFound.
func (s *Service) webhook(ctx context.Context, id uuid.UUID) (integrations.Integration, integrations.Managed, error) {
	i, err := s.Store.IntegrationByID(ctx, id)
	if err != nil {
		return integrations.Integration{}, integrations.Managed{}, err
	}
	if i.Kind == integrations.KindCommand {
		return integrations.Integration{}, integrations.Managed{}, integrations.ErrNotFound
	}
	m, err := s.ManageChannel(ctx, i.ChannelID)
	if errors.Is(err, chat.ErrNotFound) {
		return integrations.Integration{}, integrations.Managed{}, integrations.ErrNotFound
	}
	if err != nil {
		return integrations.Integration{}, integrations.Managed{}, err
	}
	// A copied webhook's row is its workflow's (ADR 0037): only the workflows
	// module changes it, after its own check of the workflow's managers.
	// Only one who manages the channel learns that it is one.
	if i.CopiedAt != nil {
		return integrations.Integration{}, integrations.Managed{}, fmt.Errorf("%w: this webhook is a workflow now", integrations.ErrConflict)
	}
	return i, m, nil
}

// UpdateWebhook changes an outgoing webhook's URL or trigger words, or an
// incoming webhook's action URL (empty removes it). Its bearer token
// changes as integrations.ChangeBearer says. A new URL makes it
// privileged when an admin sets it, and unprivileged else.
func (s *Service) UpdateWebhook(ctx context.Context, id uuid.UUID, change integrations.WebhookChange) (integrations.Integration, error) {
	i, m, err := s.webhook(ctx, id)
	if err != nil {
		return integrations.Integration{}, err
	}
	old, wasPrivileged := i.URL, i.Privileged
	if err := s.changeURL(ctx, &i, m, change.URL); err != nil {
		return integrations.Integration{}, err
	}
	// The token of a webhook an admin set up goes to the URL an admin
	// chose, maybe a listed internal host: as its secret, only an admin
	// changes it. An owner's new URL is theirs, with a token of theirs.
	if change.BearerToken != nil && wasPrivileged && i.URL == old && !m.Caller.ActsAsAdmin() {
		return integrations.Integration{}, fmt.Errorf("%w: only an admin changes the bearer token of a webhook an admin set up", integrations.ErrForbidden)
	}
	bearer, err := s.ChangeBearer(ctx, &i, old, change.BearerToken)
	if err != nil {
		return integrations.Integration{}, err
	}
	if change.TriggerWords != nil {
		if i.Kind != integrations.KindOutgoing {
			return integrations.Integration{}, integrations.Invalid("triggerWords", "only for an outgoing webhook")
		}
		if i.TriggerWords, err = integrations.NormalizeTriggerWords(*change.TriggerWords); err != nil {
			return integrations.Integration{}, err
		}
	}
	if change.Overrides != nil {
		if i.Kind != integrations.KindIncoming {
			return integrations.Integration{}, integrations.Invalid("allowOverrides", "only for an incoming webhook")
		}
		i.Overrides = *change.Overrides
	}
	if err := s.Update(ctx, integrations.WebhooksEvent(i.ChannelID), i); err != nil {
		return integrations.Integration{}, err
	}
	s.RecordChange(ctx, audit.WebhookUpdated, i, bearer)
	return i, nil
}

// RotateWebhookSecret replaces a webhook's secrets: an incoming one's
// token and signing secret, an outgoing one's signing secret. A
// privileged one's only an admin rotates: the new token would give its
// rights to a channel owner.
func (s *Service) RotateWebhookSecret(ctx context.Context, id uuid.UUID) (integrations.Issued, error) {
	i, m, err := s.webhook(ctx, id)
	if err != nil {
		return integrations.Issued{}, err
	}
	if i.Privileged && !m.Caller.ActsAsAdmin() {
		return integrations.Issued{}, fmt.Errorf("%w: only an admin rotates the secret of a webhook an admin created", integrations.ErrForbidden)
	}
	issued, err := s.Issue(&i)
	if err != nil {
		return integrations.Issued{}, err
	}
	if err := s.Store.UpdateSecret(ctx, i.ID, i.TokenHash, i.SecretSalt); err != nil {
		return integrations.Issued{}, err
	}
	s.RecordIntegration(ctx, audit.WebhookSecretRotated, i)
	return issued, nil
}

// DeleteWebhook deletes a webhook and its delivery log; its account leaves
// the channel and is disabled, and its messages stay.
func (s *Service) DeleteWebhook(ctx context.Context, id uuid.UUID) error {
	i, _, err := s.webhook(ctx, id)
	if err != nil {
		return err
	}
	if err := s.Delete(ctx, integrations.WebhooksEvent(i.ChannelID), i); err != nil {
		return err
	}
	if err := s.DropAccount(ctx, i); err != nil {
		return err
	}
	s.RecordIntegration(ctx, audit.WebhookDeleted, i)
	return nil
}

// WebhookDeliveries lists an outgoing webhook's delivery log.
func (s *Service) WebhookDeliveries(ctx context.Context, id, before uuid.UUID, limit int) (chat.Page[integrations.Delivery], error) {
	if _, _, err := s.webhook(ctx, id); err != nil {
		return chat.Page[integrations.Delivery]{}, err
	}
	return s.Deliveries(ctx, id, before, limit)
}

// changeURL sets a new URL on i and checks where it leads; an incoming
// webhook's may be removed (""), an outgoing one needs one.
func (s *Service) changeURL(ctx context.Context, i *integrations.Integration, m integrations.Managed, raw *string) error {
	if raw != nil {
		i.Privileged = m.Caller.ActsAsAdmin()
		u, err := s.newURL(i.Kind, *raw)
		if err != nil {
			return err
		}
		i.URL = u
	}
	if i.URL == "" {
		return nil
	}
	return s.CheckTarget(ctx, "url", i.URL, i.Privileged)
}

// newURL is a webhook's URL as given: "" removes an incoming one's.
func (s *Service) newURL(k integrations.Kind, raw string) (string, error) {
	if raw == "" && k == integrations.KindIncoming {
		return "", nil
	}
	if err := s.RefuseInDemo(urlUse(k)); err != nil {
		return "", err
	}
	return integrations.CheckURL("url", raw)
}

// urlUse names what a webhook's URL does, for the demo's refusal.
func urlUse(k integrations.Kind) string {
	if k == integrations.KindOutgoing {
		return "an outgoing webhook"
	}
	return "an incoming webhook's action URL"
}
