// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// The fake's service accounts' webhooks and the accounts integrations
// post as.

// IsIntegrationAccount implements integrations.Store.
func (s *Store) IsIntegrationAccount(_ context.Context, accountID uuid.UUID) (bool, error) {
	return len(s.list(func(i integrations.Integration) bool {
		return i.AccountID == accountID && i.Kind != integrations.KindAccount
	}, byID)) > 0, nil
}

// AccountWebhooks implements integrations.Store.
func (s *Store) AccountWebhooks(context.Context) ([]integrations.Integration, error) {
	return s.list(func(i integrations.Integration) bool { return i.Kind == integrations.KindAccount }, byID), nil
}

// AccountWebhookOf implements integrations.Store.
func (s *Store) AccountWebhookOf(_ context.Context, accountID uuid.UUID) (integrations.Integration, error) {
	found := s.list(func(i integrations.Integration) bool {
		return i.Kind == integrations.KindAccount && i.AccountID == accountID
	}, byID)
	if len(found) == 0 {
		return integrations.Integration{}, integrations.ErrNotFound
	}
	return found[0], nil
}
