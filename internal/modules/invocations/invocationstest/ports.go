// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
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

// Erasures is identity's answer on erased accounts: Erased its list, and
// Known the accounts it still has; an id in neither is one identity
// deleted. Its methods implement identity.Erasures.
type Erasures struct {
	Erased []uuid.UUID
	Known  []identity.User
}

// ErasedAfter implements identity.Erasures.
func (e *Erasures) ErasedAfter(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	ids := slices.SortedFunc(slices.Values(e.Erased), uuid.UUID.Compare)
	ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return id.Compare(after) <= 0 })
	return ids[:min(limit, len(ids))], nil
}

// AccountsOf implements identity.Erasures: the known and the erased
// accounts of ids.
func (e *Erasures) AccountsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	out := []identity.User{}
	for _, u := range e.Known {
		if slices.Contains(ids, u.ID) {
			out = append(out, u)
		}
	}
	for _, id := range e.Erased {
		if slices.Contains(ids, id) {
			out = append(out, identity.User{ID: id, Kind: identity.KindPerson})
		}
	}
	return out, nil
}
