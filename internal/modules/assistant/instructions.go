// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"context"
	"strconv"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// OrganizationInstructions returns the instructions every assistant
// follows in every run, empty for none, to everyone signed in: a member
// sees what governs the assistants they ask.
func (s *Service) OrganizationInstructions(ctx context.Context) (string, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return "", err
	}
	return s.store.OrganizationInstructions(ctx)
}

// SetOrganizationInstructions replaces the organization's instructions;
// admins only, at most as long as an assistant's, empty removes them. The
// audit names their length, never their text.
func (s *Service) SetOrganizationInstructions(ctx context.Context, raw string) (string, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return "", err
	}
	if !p.ActsAsAdmin() {
		return "", ErrForbidden
	}
	text, err := normalizeInstructions(raw)
	if err != nil {
		return "", err
	}
	if err := s.store.SetOrganizationInstructions(ctx, text, p.UserID, s.now()); err != nil {
		return "", err
	}
	s.audit.Record(ctx, audit.Entry{
		Action: audit.AssistantInstructionsUpdated, Target: "assistant-instructions", Actor: p.UserID, KeyID: p.KeyID,
		Details: map[string]string{"length": strconv.Itoa(utf8.RuneCountInString(text))},
	})
	return text, nil
}
