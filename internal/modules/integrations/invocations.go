// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"errors"
	"net/url"
	"uuid"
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
