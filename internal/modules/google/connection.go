// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"context"
	"time"
	"uuid"
)

// Connection is a person's own connection to a Google account, with which
// their calendar, Drive, documents and mail are read and changed in their
// name. The connectors module keeps it with its tokens (docs/explanation/connectors.md: Google
// is a built-in connector there); this module keeps none. Account is the
// address Google confirmed, Access what the person lets Aiyori use,
// Scopes what the grant holds.
type Connection struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Account   string
	Access    []Access
	Scopes    string
	CreatedAt time.Time
}

// Connections are the people's own Google connections, which the
// connectors module keeps; the module's wire answers it with that
// module's service. It checks no caller: the parts ask it for the person
// they act for.
type Connections interface {
	// Of lists person's connections, oldest first; none while an admin
	// turned the connector off.
	Of(ctx context.Context, person uuid.UUID) ([]Connection, error)
	// Token is a fresh access token of c; ErrGrantRefused when Google
	// refused it or it is gone.
	Token(ctx context.Context, c Connection) (string, error)
	// Renew refreshes the grants old enough that Google might let them
	// lapse unused.
	Renew(ctx context.Context) error
}

// AccountID is a Google account: the address a person knows it by, and
// Google's stable id of it (OpenID Connect's subject), which stays when
// the address changes.
type AccountID struct {
	Address string
	Subject string
}
