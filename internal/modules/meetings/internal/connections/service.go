// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package connections is a person's own connections to a meeting tool
// (Google), which the connectors module keeps with their tokens
// (docs/explanation/connectors.md: Google is a built-in connector there,
// connected under Settings →
// Connectors): the connection to act with, picked by account, and its
// access token for the calls made in their name and the transcripts
// followed with it.
package connections

import (
	"context"
	"errors"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// Service picks and opens the people's connections on the module's
// facade.
type Service struct{ *meetings.Service }

// NewService returns the part on the module's facade.
func NewService(core *meetings.Service) *Service {
	return &Service{Service: core}
}

// Connection is person's connection at tool to account, or with account
// empty their first; ErrNotConnected when they have none,
// ErrInvalidInput when account is not one of theirs.
func (s *Service) Connection(ctx context.Context, person uuid.UUID, tool meetings.Tool, account string) (meetings.Connection, error) {
	list, err := s.Connections.Of(ctx, person, tool)
	if err != nil {
		return meetings.Connection{}, err
	}
	account = connectors.AccountAddress(account)
	i := slices.IndexFunc(list, func(c meetings.Connection) bool {
		return account == "" || c.Account == account
	})
	switch {
	case i >= 0:
		return list[i], nil
	case account != "" && len(list) > 0:
		return meetings.Connection{}, meetings.Invalid("account", "one of your connected accounts: "+accountsOf(list))
	}
	return meetings.Connection{}, meetings.ErrNotConnected
}

// accountsOf names the connections' accounts.
func accountsOf(list []meetings.Connection) string {
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = c.Account
	}
	return strings.Join(out, ", ")
}

// Access is c's fresh access token; a grant the tool refused is
// ErrNotConnected, and the person connects the account again.
func (s *Service) Access(ctx context.Context, c meetings.Connection) (string, error) {
	token, err := s.Connections.Token(ctx, c)
	if errors.Is(err, meetings.ErrGrantRefused) {
		return "", meetings.ErrNotConnected
	}
	return token, err
}

// ActorOf is the person as their connection at the tool to account (their
// first, with account empty) acts, with a fresh access token;
// ErrNotConnected when they have none or the tool refused it.
func (s *Service) ActorOf(ctx context.Context, userID uuid.UUID, tool meetings.Tool, account string) (meetings.Actor, error) {
	c, err := s.Connection(ctx, userID, tool, account)
	if errors.Is(err, meetings.ErrInvalidInput) {
		return meetings.Actor{}, meetings.ErrNotConnected // that account is no longer connected
	}
	if err != nil {
		return meetings.Actor{}, err
	}
	access, err := s.Access(ctx, c)
	return meetings.Actor{UserID: userID, Access: access, Account: c.Account}, err
}

// Granted tells whether c's grant takes scope, such as a Follower's: one
// made before the admin named a topic does not, and the person connects
// again (ErrNotConnected), which asks for it.
func Granted(c meetings.Connection, scope string) bool {
	return slices.Contains(strings.Fields(c.Scopes), scope)
}
