// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// PersonalData is what the rules keep of one person (ADR 0016): the rules
// of their direct conversations and the tool calls they were asked to
// confirm.
type PersonalData struct {
	Rules         []Hook
	Confirmations []runs.Confirmation
}

// PersonalDataOf returns a person's rules and confirmations, for their
// data export; compliance has checked who asks.
func (s *Service) PersonalDataOf(ctx context.Context, userID uuid.UUID) (PersonalData, error) {
	rules, err := s.store.Hooks(ctx, ScopePerson, userID)
	if err != nil {
		return PersonalData{}, err
	}
	asked, err := s.store.ConfirmationsBy(ctx, userID)
	if err != nil {
		return PersonalData{}, err
	}
	return PersonalData{Rules: NewChain(rules).hooks, Confirmations: asked}, nil
}

// ErasePerson removes a deleted account's rules and decided
// confirmations; the calls still waiting end at once and name nobody, so
// the work role's sweep closes their answers. It may run again.
func (s *Service) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	return s.store.ErasePerson(ctx, userID, s.now())
}
