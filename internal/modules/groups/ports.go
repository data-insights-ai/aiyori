// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store keeps the groups and their members.
type Store interface {
	// InTx runs fn in one transaction.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Insert stores a group without members; ErrConflict when another
	// group has its handle.
	Insert(ctx context.Context, g Group) error
	// ByID and ForUpdate (locked until the transaction ends) return a
	// group without its members; All lists them by handle.
	ByID(ctx context.Context, id uuid.UUID) (Group, error)
	// ByIDs returns those of ids that exist, without members.
	ByIDs(ctx context.Context, ids []uuid.UUID) ([]Group, error)
	ForUpdate(ctx context.Context, id uuid.UUID) (Group, error)
	All(ctx context.Context) ([]Group, error)
	// Update stores the handle, name and time; ErrConflict as above.
	Update(ctx context.Context, g Group) error
	// Delete deletes a group and its memberships.
	Delete(ctx context.Context, id uuid.UUID) error
	// AddMember and RemoveMember report whether they changed it.
	AddMember(ctx context.Context, groupID, userID uuid.UUID, at time.Time) (bool, error)
	RemoveMember(ctx context.Context, groupID, userID uuid.UUID) (bool, error)
	CountMembers(ctx context.Context, groupID uuid.UUID) (int, error)
	// Members returns an entry for each of the groups that exists: every
	// account in it, in the order they were added; the service leaves out
	// who is no enabled person.
	Members(ctx context.Context, groupIDs []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error)
	// EraseMember takes the account out of every group; with created also
	// deletes the groups it created (a demo visitor's).
	EraseMember(ctx context.Context, userID uuid.UUID, created bool) error
	// Emit writes EventUpdated for the group to the directory, and
	// EmitMembers EventMemberAdded or EventMemberRemoved for each of the
	// people, together; only inside InTx.
	Emit(ctx context.Context, groupID uuid.UUID) error
	EmitMembers(ctx context.Context, groupID uuid.UUID, added bool, userIDs ...uuid.UUID) error
	// Share returns a group without members, held shared until the
	// transaction ends: a change of it (ForUpdate) waits.
	Share(ctx context.Context, id uuid.UUID) (Group, error)
	// MemberSince is when the account joined the group; false when it is
	// not in it.
	MemberSince(ctx context.Context, groupID, userID uuid.UUID) (time.Time, bool, error)
	// SetClaim marks the group as managed by the provider's claim, or
	// clears it (nil); ErrConflict when another group has the claim.
	SetClaim(ctx context.Context, id uuid.UUID, provider *uuid.UUID, claim string, at time.Time) error
	// ClaimGroups are the provider's claim-managed groups, locked in id
	// order.
	ClaimGroups(ctx context.Context, providerID uuid.UUID) ([]Group, error)
	// Managed is a page of the groups a provider manages, by creation, and
	// how many match in all.
	Managed(ctx context.Context, providerID uuid.UUID, q ManagedQuery) ([]Group, int, error)
	// ManagedOf are the provider's groups the account is in, locked in id
	// order.
	ManagedOf(ctx context.Context, providerID, userID uuid.UUID) ([]Group, error)
}

// Providers names the sign-on providers, for the groups they manage,
// and tells which accounts one manages, the only members its groups take;
// identity's provisioning answers it.
type Providers interface {
	ProviderNames(ctx context.Context) (map[uuid.UUID]string, error)
	ManagedOf(ctx context.Context, providerID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
}

// People tells which accounts are enabled people of the organization,
// guests left out (docs/explanation/guests.md), in their order; identity's service answers
// it.
type People interface {
	InsidersOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Workspace reads who may create groups (identity.Workspace.GroupCreation).
type Workspace interface {
	Workspace(ctx context.Context) (identity.Workspace, error)
}

// Audit records what changed a group.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Channels are chat's linked groups (grouplinks), which follow a
// member's change; chat answers it.
type Channels interface {
	// Follow tells chat whether the person is in the group, and since
	// when.
	Follow(ctx context.Context, groupID, userID uuid.UUID, member bool, since time.Time) error
	Forget(ctx context.Context, groupID uuid.UUID) error
	// Recheck and RecheckLinker remove the links made under a manager's
	// right that went: of the group, given who manages it now (zero for
	// none), or of an account (in one channel, or zero for all), given the
	// groups it still manages.
	Recheck(ctx context.Context, groupID, manager uuid.UUID) error
	RecheckLinker(ctx context.Context, userID, channelID uuid.UUID, manages []uuid.UUID) error
	// Sweep takes out who came to a channel through a group it follows no
	// more, and returns how many left.
	Sweep(ctx context.Context) (int, error)
	// LinkedToPrivate reports whether the group is linked to a private
	// channel.
	LinkedToPrivate(ctx context.Context, groupID uuid.UUID) (bool, error)
}

// Ports are what the service is built on.
type Ports struct {
	Store     Store
	People    People
	Workspace Workspace
	Audit     Audit
	// Providers is optional: without it a managed group's mark names no
	// provider and no managed group is created or changed.
	Providers Providers
	// Channels is optional: without it no channel follows a group.
	Channels Channels
	Now      func() time.Time
}
