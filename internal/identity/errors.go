// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"errors"
	"fmt"
	"time"
)

// The errors the service returns. The HTTP adapter maps each to a status;
// none of them carries a secret.
var (
	// ErrUnauthenticated: no valid session.
	ErrUnauthenticated = errors.New("identity: not signed in")
	// ErrForbidden: signed in, but the role does not allow it.
	ErrForbidden = errors.New("identity: not allowed")
	// ErrNotFound: the object does not exist or is not the caller's.
	ErrNotFound = errors.New("identity: not found")
	// ErrInvalidInput: a field is malformed.
	ErrInvalidInput = errors.New("identity: invalid input")
	// ErrInviteInvalid: the invitation is unknown, used or expired. One
	// error for all three, so a link reveals nothing about others.
	ErrInviteInvalid = errors.New("identity: the invitation is not valid")
	// ErrPendingInvite: the address has a pending invitation already (the
	// store's answer to a second one; the service turns it into a refusal).
	ErrPendingInvite = errors.New("identity: the address has a pending invitation")
	// ErrCeremonyFailed: a passkey registration or sign-in did not verify,
	// or its challenge expired.
	ErrCeremonyFailed = errors.New("identity: the passkey could not be verified")
	// ErrTooLarge: an upload is larger than allowed.
	ErrTooLarge = errors.New("identity: too large")
	// ErrConflict: the change clashes with what exists (a provider of the
	// same issuer and client, the last way to sign in).
	ErrConflict = errors.New("identity: conflict")
	// ErrSignOnFailed: a single sign-on did not verify, or the provider
	// could not be reached. Its cause stays in the server log.
	ErrSignOnFailed = errors.New("identity: the single sign-on failed")
	// ErrSignOnRefused: the account is disabled, or the linking session ended.
	ErrSignOnRefused = errors.New("identity: the single sign-on was refused")
	// ErrSignOnUnknown: no account is linked and the rules create none.
	ErrSignOnUnknown = errors.New("identity: no account for this sign-on")
	// ErrSignOnUnverified: the provider may create accounts for the
	// address's domain, but did not vouch for the address as its kind
	// requires (email_verified, Google's hd, Entra's xms_edov).
	ErrSignOnUnverified = errors.New("identity: the provider did not verify the address")
	// ErrSignOnTaken: the provider's account is linked to another account.
	ErrSignOnTaken = errors.New("identity: the sign-on is linked to another account")
	// ErrSignOnOtherAddress: a sign-on that accepts an invitation vouched
	// for another address than the invitation's, where it must vouch for
	// exactly that one (a recovery; under "SSO only" every invitation).
	ErrSignOnOtherAddress = errors.New("identity: the sign-on is for another address than the invitation's")
	// ErrLogoutInvalid: a provider's logout token did not verify.
	ErrLogoutInvalid = errors.New("identity: the logout token is invalid")
	// ErrLogoutReplayed: a provider's logout token was used before.
	ErrLogoutReplayed = errors.New("identity: the logout token was used before")
	// ErrRateLimited: too many calls; try again later.
	ErrRateLimited = errors.New("identity: too many requests")
	// ErrSignInAgain: the change needs a browser session signed in within
	// FreshSession, so a session left open on a shared computer cannot make
	// it.
	ErrSignInAgain = errors.New("identity: this change needs a sign-in within the last 10 minutes; sign in again")
)

// ErrWrongRuntime: the operation is of the other runtime than the agent's
// (ADR 0040): a hosted agent's versions, evaluations or notes asked of an
// external agent, an external one's keys, webhook or envelope of a hosted
// agent. A conflict, answered as the problem type wrong-runtime, and only
// to whoever manages the agent; anyone else gets ErrNotFound as before.
var ErrWrongRuntime = fmt.Errorf("%w: the agent runs elsewhere; this is the other runtime's", ErrConflict)

// LogoutKeysBusyError: a logout token needs the provider's current keys,
// which could not be fetched yet: the last fetch was too recent (one a
// minute, so forged tokens cannot make one each), it failed, or the request
// ended while it waited for another's fetch. The provider retries after
// RetryAfter, as it must after rotating its key. Cause is why the keys
// could not be fetched, redacted (nil when they were fetched moments ago).
type LogoutKeysBusyError struct {
	RetryAfter time.Duration
	Cause      error
}

func (e *LogoutKeysBusyError) Error() string {
	return "identity: the provider's current keys could not be fetched yet"
}

// Unwrap returns Cause.
func (e *LogoutKeysBusyError) Unwrap() error { return e.Cause }
