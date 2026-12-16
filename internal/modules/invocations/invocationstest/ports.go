// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"context"
	"errors"
	"slices"
	"uuid"
)

// ErrDuplicate is the fake's refusal of a second row of the same key, as
// the database's primary key refuses it.
var ErrDuplicate = errors.New("invocationstest: duplicate key")

// Holds is an invocations.Holds that names the conversations set in it.
type Holds struct{ Conversations []uuid.UUID }

// HeldConversations implements invocations.Holds.
func (h *Holds) HeldConversations(context.Context) ([]uuid.UUID, error) {
	return slices.Clone(h.Conversations), nil
}

// Owners is an invocations.Owners by a map from a person to their agents.
type Owners map[uuid.UUID][]uuid.UUID

// AgentsOwnedBy implements invocations.Owners.
func (o Owners) AgentsOwnedBy(_ context.Context, person uuid.UUID) ([]uuid.UUID, error) {
	return slices.Clone(o[person]), nil
}
