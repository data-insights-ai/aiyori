// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"errors"
	"net/url"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// WebhookOf is what the invocations module derives an agent's runtime
// from (invocations.Webhooks, ADR 0040): the host the account's webhook
// sends to, empty without one, and whether the account is an
// integration's, which is never invoked without membership.
func (s *Service) WebhookOf(ctx context.Context, account uuid.UUID) (string, bool, error) {
	integration, err := s.p.Store.IsIntegrationAccount(ctx, account)
	if err != nil {
		return "", false, err
	}
	hook, err := s.p.Store.AccountWebhookOf(ctx, account)
	switch {
	case errors.Is(err, ErrNotFound):
		return "", integration, nil
	case err != nil:
		return "", false, err
	}
	u, err := url.Parse(hook.URL)
	if err != nil {
		return "", false, err
	}
	return u.Hostname(), integration, nil
}

// Invocations is the invocations module as a service account's webhook
// needs it (ADR 0040): a delivery to a member is logged as an invocation
// with trigger membership, an external agent that is no member gets its
// envelope with a read handle, and either closes once its delivery ended
// for good. Without it (WithInvocations) no delivery is logged and no
// envelope is sent.
type Invocations interface {
	Reached(ctx context.Context, id, account, asker, channel, message uuid.UUID) error
	ExternalOf(ctx context.Context, message uuid.UUID) ([]invocations.Invocation, error)
	Hand(ctx context.Context, id uuid.UUID) (invocations.Handed, bool, error)
	Delivered(ctx context.Context, id uuid.UUID, delivered bool) error
	Unreachable(ctx context.Context, agent uuid.UUID) error
}

// WithInvocations logs deliveries to agents and sends envelopes through
// inv.
func WithInvocations(inv Invocations) Option { return func(s *Service) { s.p.Invocations = inv } }

// noInvocations logs nothing and asks no external agent.
type noInvocations struct{}

func (noInvocations) Reached(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return nil
}

func (noInvocations) ExternalOf(context.Context, uuid.UUID) ([]invocations.Invocation, error) {
	return nil, nil
}

func (noInvocations) Hand(context.Context, uuid.UUID) (invocations.Handed, bool, error) {
	return invocations.Handed{}, false, nil
}

func (noInvocations) Delivered(context.Context, uuid.UUID, bool) error { return nil }

func (noInvocations) Unreachable(context.Context, uuid.UUID) error { return nil }
