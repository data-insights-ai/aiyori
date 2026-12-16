// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// ErrDuplicate is the fake's refusal of a second row of the same key, as
// the database's primary key refuses it.
var ErrDuplicate = errors.New("invocationstest: duplicate key")

// Holds keeps what Scope names; its Held is an invocations.Holds.
type Holds struct{ Scope records.HeldScope }

// Held reads the scope.
func (h *Holds) Held(context.Context) (records.HeldScope, error) {
	return records.HeldScope{Channels: slices.Clone(h.Scope.Channels), Custodians: slices.Clone(h.Scope.Custodians)}, nil
}

// Owners is an invocations.Owners by a map from a person to their agents.
type Owners map[uuid.UUID][]uuid.UUID

// AgentsOwnedBy implements invocations.Owners.
func (o Owners) AgentsOwnedBy(_ context.Context, person uuid.UUID) ([]uuid.UUID, error) {
	return slices.Clone(o[person]), nil
}

// Members is an invocations.Members by a map from a conversation to its
// members.
type Members map[uuid.UUID][]uuid.UUID

// MembersAmong implements invocations.Members.
func (m Members) MembersAmong(_ context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	for _, id := range ids {
		if slices.Contains(m[channelID], id) {
			out = append(out, id)
		}
	}
	return out, nil
}
