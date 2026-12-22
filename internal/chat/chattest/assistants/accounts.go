// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package assistants is chat with assistants that answer, on chattest's
// fakes: the accounts that mark some as assistants, and Answers, the core
// and the parts that answer on one store.
package assistants

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// AssistantAccounts marks some accounts as assistants, and some of them
// as a person's (Owners), which only their owner and admins add and
// manage.
type AssistantAccounts struct {
	chattest.Accounts
	Assistants map[uuid.UUID]bool
	Owners     map[uuid.UUID]uuid.UUID
	// Services are service accounts: agents that are external or none.
	Services map[uuid.UUID]bool
	// GuestIDs are the guests among the accounts (docs/explanation/guests.md).
	GuestIDs map[uuid.UUID]bool
}

// Guests implements chat.Accounts: those of ids in GuestIDs.
func (a AssistantAccounts) Guests(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !a.GuestIDs[id] }), nil
}

// manages: the caller owns the assistant, or is an admin.
func (a AssistantAccounts) manages(ctx context.Context, id uuid.UUID) bool {
	p, err := identity.PrincipalFrom(ctx)
	owner, owned := a.Owners[id]
	return err == nil && a.Assistants[id] && (p.ActsAsAdmin() || owned && owner == p.UserID)
}

// Addable implements chat.Accounts.
func (a AssistantAccounts) Addable(ctx context.Context, ids []uuid.UUID) error {
	for _, id := range ids {
		if _, owned := a.Owners[id]; owned && !a.manages(ctx, id) {
			return chat.ErrNotFound
		}
	}
	return a.Accounts.Addable(ctx, ids)
}

// Manages implements chat.Accounts.
func (a AssistantAccounts) Manages(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !a.manages(ctx, id) }), nil
}

// Kinds implements chat.Accounts.
func (a AssistantAccounts) Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	kinds, err := a.Accounts.Kinds(ctx, ids)
	for id := range kinds {
		if a.Assistants[id] {
			kinds[id] = identity.KindAssistant
		}
		if a.Services[id] {
			kinds[id] = identity.KindService
		}
	}
	return kinds, err
}
