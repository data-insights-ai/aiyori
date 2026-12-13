// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"fmt"
	"strings"
	"uuid"
)

// TokenConnection is a credential entered for a server that signs in with
// one (AuthToken): whose connection it makes and the credential, never
// stored in the clear.
type TokenConnection struct {
	ServerID uuid.UUID
	Side     Side
	OwnerID  uuid.UUID
	Token    string
}

// maxToken bounds a credential: API keys and bearer tokens are far
// shorter, a JWT a few KiB.
const maxToken = 8192

// ConnectWithToken stores the credential of a server that takes one as
// side's connection, sealed like a sign-in's tokens and never shown
// again; connecting again replaces it. The same people connect as for a
// sign-in. Like an AI key (ADR 0009) it gives Aiyori access to an outside
// service, not access to Aiyori, so an API key may enter one.
func (s *Service) ConnectWithToken(ctx context.Context, in TokenConnection) (Connection, error) {
	p, err := principal(ctx)
	if err != nil {
		return Connection{}, err
	}
	in.OwnerID = sideOwner(p, in.Side, in.OwnerID)
	if err := s.managesSide(ctx, p, in.Side, in.OwnerID); err != nil {
		return Connection{}, err
	}
	srv, err := s.store.Server(ctx, in.ServerID)
	if err != nil {
		return Connection{}, fmt.Errorf("%w: serverId: no such server in the catalog", ErrInvalidInput)
	}
	in.Token = strings.TrimSpace(in.Token)
	switch {
	case srv.Auth != AuthToken:
		return Connection{}, invalidField("serverId", "a server that signs in with a token")
	case in.Token == "" || len(in.Token) > maxToken || strings.ContainsAny(in.Token, " \t\r\n"):
		return Connection{}, invalidField("token", fmt.Sprintf("1 to %d characters without spaces", maxToken))
	}
	return s.saveConnection(ctx, p, signIn{ServerID: srv.ID, Side: in.Side, OwnerID: in.OwnerID, Resource: srv.URL}, Tokens{Access: in.Token})
}
