// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package push is delivery's web push: a person's choice and browsers'
// subscriptions, and the pushes of new notifications and of messages at
// the level all, which the module hears through the outbox relay.
package push

import "github.com/data-insights-ai/aiyori/internal/modules/delivery"

// Service turns push on and off, keeps the subscriptions and pushes, on
// the module's facade.
type Service struct {
	*delivery.Service
}

// NewService returns the part on the module's facade.
func NewService(core *delivery.Service) *Service { return &Service{Service: core} }
