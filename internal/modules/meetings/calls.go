// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
)

// Grants is a meeting tool's authorization server as the module uses it:
// the code flow with PKCE for the app's credentials and a redirect, run
// by rho-kit's OAuth Connector, and the revocation of a grant.
type Grants interface {
	// OAuth is the tool's authorization server for the app's credentials
	// and the redirect, with the scopes the module needs there.
	OAuth(c Credentials, redirect string) oauth2.Provider
	// Revoke ends a grant at the tool, by its refresh or access token.
	Revoke(ctx context.Context, c Credentials, token string) error
}

// Provider creates video calls at a meeting tool (internal/google
// answers it for Google Meet). The acting party is passed in, so a
// connection of the organization (Zoom's Server-to-Server app, Teams
// with an application access policy) would be a further kind of Actor, not another Provider.
type Provider interface {
	// Scopes are what calls need of a person's grant at the tool, with
	// the Follower's scope while transcripts come in: the google module
	// asks for them at every sign-in (Service.CallScopes).
	Scopes(transcripts bool) []string
	// CreateCall creates a call in the name of as and returns it; a token
	// the tool refuses is ErrGrantRefused.
	CreateCall(ctx context.Context, as Actor, in CallRequest) (Call, error)
}

// Actor is whom a call is created for and how the tool knows them. Today
// it is a person's own connection: their user and their access token at
// the tool. An organization's connection would add the person's account
// at the tool to act for with the organization's token.
type Actor struct {
	UserID uuid.UUID
	Access string
	// Account is the account at the tool the token is for.
	Account string
}

// CallRequest is what a call is asked with.
type CallRequest struct {
	// Title names the call in its card; the tool may keep none.
	Title string
}

// Call is a video call a Provider created: its join link, the code people
// may dial in with, its title and its times. A call open from now has no
// End.
type Call struct {
	Tool Tool
	// Account is the account at the tool it was created with.
	Account string
	URL     string
	Code    string
	Title   string
	Start   time.Time
	End     *time.Time
	// Space is the tool's name of the call's room, which its events name.
	Space string
}

// Connection is a person's own connection to an account at a meeting
// tool (Google), with which calls are created in their name. The
// connectors module keeps it with its tokens (docs/explanation/connectors.md: Google is a
// built-in connector there); this module keeps none. Account is the
// address the tool confirmed, Scopes what the grant holds.
type Connection struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Tool      Tool
	Account   string
	Scopes    string
	CreatedAt time.Time
}

// ErrNotConnected: the person has not connected their account at the
// tool, or the tool refused the connection; they connect (again), then
// create the call.
var ErrNotConnected = fmt.Errorf("%w: connect your account at the meeting tool first, under Settings → Connectors", ErrConflict)

// Connections are the people's own connections to the tools, which the
// connectors module keeps; the module's wire answers it with that
// module's service. It checks no caller: the parts ask it for the person
// they act for.
type Connections interface {
	// Of lists person's connections at tool, oldest first; none while an
	// admin turned the tool's connector off.
	Of(ctx context.Context, person uuid.UUID, tool Tool) ([]Connection, error)
	// Token is a fresh access token of c; ErrGrantRefused when the tool
	// refused it or it is gone.
	Token(ctx context.Context, c Connection) (string, error)
}

// ProviderOf is the call provider of tool; ErrInvalidInput for a tool that
// creates no calls.
func (s *Service) ProviderOf(tool Tool) (Provider, error) {
	p, ok := s.Providers[tool]
	if !ok {
		return nil, Invalid("tool", "a meeting tool that creates video calls")
	}
	return p, nil
}

// CallTools lists the call providers whose installation app an admin set
// up (CallApps), in the order of the tools' names.
func (s *Service) CallTools(ctx context.Context) ([]Tool, error) {
	var out []Tool
	for _, tool := range slices.Sorted(maps.Keys(s.Providers)) {
		ok, err := s.CallApps.HasApp(ctx, tool)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, tool)
		}
	}
	return out, nil
}

// IsNotConnected tells whether err means the person must connect first.
func IsNotConnected(err error) bool { return errors.Is(err, ErrNotConnected) }
