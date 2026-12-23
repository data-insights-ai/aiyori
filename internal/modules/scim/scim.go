// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package scim is the provisioning module (docs/explanation/provisioning.md,
// docs/adr/0018-feature-modules.md): the SCIM 2.0 endpoint an identity
// provider (Okta, Microsoft Entra) creates, changes, deactivates and
// deletes accounts and groups through, and the operations admins connect
// a sign-on provider's provisioning with. It keeps nothing itself:
// identity's provisioning part holds the connections and decides what a
// managed account may change, and the groups module holds the groups.
package scim

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
)

// ModuleName is the module's name: its fragment.
const ModuleName = "scim"

// Provisioning is identity's provisioning part as the module calls it.
type Provisioning interface {
	Caller(ctx context.Context, write bool) (identity.ProvisioningAccount, error)
	Synced(ctx context.Context, failure string) error
	Users(ctx context.Context, q provisioning.UserQuery) ([]provisioning.Provisioned, int, error)
	User(ctx context.Context, id uuid.UUID) (provisioning.Provisioned, error)
	CreateUser(ctx context.Context, a provisioning.Account) (provisioning.Provisioned, error)
	UpdateUser(ctx context.Context, id uuid.UUID, a provisioning.Account) (provisioning.Provisioned, error)
	ChangeUser(ctx context.Context, id uuid.UUID, change func(provisioning.Provisioned) (provisioning.Account, error)) (provisioning.Provisioned, error)
	RemoveUser(ctx context.Context, id uuid.UUID) error
	Connections(ctx context.Context) ([]provisioning.Connection, error)
	Connect(ctx context.Context, providerID uuid.UUID) (provisioning.Connected, error)
	RotateToken(ctx context.Context, providerID uuid.UUID) (provisioning.Connected, error)
	Disconnect(ctx context.Context, providerID uuid.UUID) error
	Adopt(ctx context.Context, providerID, userID uuid.UUID, externalID string) (provisioning.Provisioned, error)
}

// Groups is the groups module's service as the module calls it, for the
// groups a provider manages.
type Groups interface {
	ManagedGroups(ctx context.Context, by identity.ProvisioningAccount, q groups.ManagedQuery) ([]groups.Group, int, error)
	ManagedGroup(ctx context.Context, by identity.ProvisioningAccount, id uuid.UUID) (groups.Group, error)
	CreateManaged(ctx context.Context, by identity.ProvisioningAccount, m groups.Managed) (groups.Group, error)
	ReplaceManaged(ctx context.Context, by identity.ProvisioningAccount, id uuid.UUID, m groups.Managed) (groups.Group, error)
	ChangeManaged(ctx context.Context, by identity.ProvisioningAccount, id uuid.UUID,
		change func(groups.Managed) (groups.Managed, error)) (groups.Group, error)
	DeleteManaged(ctx context.Context, by identity.ProvisioningAccount, id uuid.UUID) error
}

var (
	_ Provisioning = (*provisioning.Service)(nil)
	_ Groups       = (*groups.Service)(nil)
)
