// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package digest is delivery's daily email digest of a person's inbox:
// the choice of its hour, the confirmation of the address, the round that
// sends the digests due and the texts of pushes and mails.
package digest

import "github.com/data-insights-ai/aiyori/internal/modules/delivery"

// Service turns the digest on and off, confirms its address and sends
// the digests due, on the module's facade.
type Service struct {
	*delivery.Service
}

// NewService returns the part on the module's facade.
func NewService(core *delivery.Service) *Service { return &Service{Service: core} }
