// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"errors"
	"fmt"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
)

// ModuleName is the module's name: its schema, its fragment and the name
// the modules that need it give.
const ModuleName = "connectors"

// The errors the services return; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: it does not exist, or the caller may not see it (the
	// two look the same from outside).
	ErrNotFound = errors.New("connectors: not found")
	// ErrForbidden: the caller sees it but may not do this.
	ErrForbidden = errors.New("connectors: not allowed")
	// ErrInvalidInput: a field is malformed.
	ErrInvalidInput = errors.New("connectors: invalid input")
	// ErrConflict: a name or a binding is taken.
	ErrConflict = errors.New("connectors: taken")
	// ErrNotConnected: the side has no connection to the server, or the
	// server refused it; its owner connects (again).
	ErrNotConnected = errors.New("connectors: not connected")
	// ErrAppGone: the app a sign-in finishes with was removed or replaced
	// meanwhile, an own app or the installation's; the person (or the
	// admin) adds it again, and the person connects again.
	ErrAppGone = fmt.Errorf("%w: the Google app this sign-in used was removed meanwhile", ErrNotFound)
)

// oauthFailure names the class of rho-kit's refusal of an answer, empty
// for any other error.
func oauthFailure(err error) string {
	for _, c := range []struct {
		err  error
		name string
	}{
		{oauth2.ErrStateNotFound, "stateNotFound"}, {oauth2.ErrStateMismatch, "stateMismatch"}, {oauth2.ErrProviderError, "providerError"},
		{oauth2.ErrIssuerMismatch, "issuerMismatch"}, {oauth2.ErrCodeExchange, "codeExchange"},
	} {
		if errors.Is(err, c.err) {
			return c.name
		}
	}
	return ""
}

// signInFailed is the person's ProblemSignIn, logged once with the check
// that refused it and its cause, so a sign-in that fails can be told
// apart from the others. It never logs the code, a token, the state or
// an address.
func (s *Service) signInFailed(ctx context.Context, si signIn, check string, attrs ...any) error {
	attrs = append([]any{"check", check, "server", si.ServerID.String(), "builtin", si.Builtin, "ownApp", si.OwnApp}, attrs...)
	s.log.WarnContext(ctx, "connector sign-in failed", attrs...)
	return failed(ProblemSignIn)
}
