// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
)

// Accounts is identity's answer to the module: the reminders module's fake
// (enabled accounts, keys, assistants with their owners), and the kinds,
// each account a person unless it is an assistant there or a service
// account (Services: an integration's, a workflow's).
type Accounts struct {
	moduletest.Accounts
	Services map[uuid.UUID]bool
}

// NewAccounts returns accounts with the given ones enabled.
func NewAccounts(enabled ...uuid.UUID) Accounts {
	return Accounts{Accounts: moduletest.NewAccounts(enabled...), Services: map[uuid.UUID]bool{}}
}

// Kinds implements memory.Accounts.
func (a Accounts) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	out := make(map[uuid.UUID]identity.Kind, len(ids))
	for _, id := range ids {
		out[id] = identity.KindPerson
		if _, ok := a.Assistants[id]; ok {
			out[id] = identity.KindAssistant
		}
		if a.Services[id] {
			out[id] = identity.KindService
		}
	}
	return out, nil
}
