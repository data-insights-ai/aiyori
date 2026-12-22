// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package connections is a person's own Google connections, which the
// connectors module keeps with their tokens (docs/explanation/connectors.md: Google is a
// built-in connector there, connected under Settings → Connectors): the
// connection to act with, picked by account and access, and its access
// token for the parts that act in their name (calendar, Drive, documents,
// mail; reach.go), and the renewal of the grants.
package connections

import (
	"context"
	"errors"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// Service picks and opens the people's connections on the module's
// facade.
type Service struct{ *google.Service }

// NewService returns the part on the module's facade.
func NewService(core *google.Service) *Service { return &Service{Service: core} }

// Connection is person's connection to account, or with account empty
// their first that holds a (any, with a empty); ErrNotConnected when none
// of theirs holds a, ErrInvalidInput when account is not one of those
// that do.
func (s *Service) Connection(ctx context.Context, person uuid.UUID, account string, a google.Access) (google.Connection, error) {
	list, err := s.Connections.Of(ctx, person)
	if err != nil {
		return google.Connection{}, err
	}
	account = connectors.AccountAddress(account)
	i := slices.IndexFunc(list, func(c google.Connection) bool {
		return (account == "" || c.Account == account) && (a == "" || c.Holds(a))
	})
	switch {
	case i >= 0:
		return list[i], nil
	case account != "" && slices.ContainsFunc(list, func(c google.Connection) bool { return a == "" || c.Holds(a) }):
		return google.Connection{}, google.Invalid("account", "one of your connected accounts that grants this: "+accountsOf(list, a))
	}
	return google.Connection{}, google.ErrNotConnected
}

// accountsOf names the connections' accounts that hold a.
func accountsOf(list []google.Connection, a google.Access) string {
	var out []string
	for _, c := range list {
		if a == "" || c.Holds(a) {
			out = append(out, c.Account)
		}
	}
	return strings.Join(out, ", ")
}

// Access is c's fresh access token; a grant Google refused is
// ErrNotConnected, and the person connects the account again.
func (s *Service) Access(ctx context.Context, c google.Connection) (string, error) {
	token, err := s.Connections.Token(ctx, c)
	if errors.Is(err, google.ErrGrantRefused) {
		return "", google.ErrNotConnected
	}
	return token, err
}

// RenewConnections has the connectors module refresh the people's grants
// that are old enough to lapse unused (Google's after six months), in the
// module's hourly round.
func (s *Service) RenewConnections(ctx context.Context) error {
	return s.Connections.Renew(ctx)
}
