// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"context"
	"slices"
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

// IntegrationAccountsAmong implements integrations.Store.
func (s *Store) IntegrationAccountsAmong(_ context.Context, accountIDs []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, i := range s.list(func(i integrations.Integration) bool {
		return slices.Contains(accountIDs, i.AccountID) && i.Kind != integrations.KindAccount
	}, byID) {
		if !slices.Contains(out, i.AccountID) {
			out = append(out, i.AccountID)
		}
	}
	return out, nil
}

// AccountWebhooksOf implements integrations.Store.
func (s *Store) AccountWebhooksOf(_ context.Context, accountIDs []uuid.UUID) ([]integrations.Integration, error) {
	return s.list(func(i integrations.Integration) bool {
		return i.Kind == integrations.KindAccount && slices.Contains(accountIDs, i.AccountID)
	}, byID), nil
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
