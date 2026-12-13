// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations

import (
	"errors"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Reason tells apart refusals of an invitation that share a status, so
// that a client says what to do about each (InviteProblem.reason).
type Reason string

// The reasons an admin hears. A member hears none: one text for every
// address that has an account (errNotInvitable).
const (
	ReasonAccountDisabled  Reason = "accountDisabled"
	ReasonOperatorRecovers Reason = "operatorRecovers"
	ReasonNoMail           Reason = "noMail"
	ReasonMailFailed       Reason = "mailFailed"
	ReasonSSOOnly          Reason = "ssoOnly"
)

// refusal is an invitation's error with its reason.
type refusal struct {
	reason Reason
	err    error
}

func (r *refusal) Error() string { return r.err.Error() }
func (r *refusal) Unwrap() error { return r.err }

// refused is the error kind with text, for reason.
func refused(reason Reason, kind error, text string) error {
	return &refusal{reason: reason, err: fmt.Errorf("%w: %s", kind, text)}
}

// ReasonOf is the reason of an invitation's refusal, false for one that
// has none.
func ReasonOf(err error) (Reason, bool) {
	if r, ok := errors.AsType[*refusal](err); ok {
		return r.reason, true
	}
	return "", false
}

var (
	errAccountDisabled = refused(ReasonAccountDisabled, identity.ErrInvalidInput, "email: the account is disabled; enable it first")
	// errOperatorRecovers refuses an admin's recovery of an account whose
	// takeover would give the admin more than its own role, an admin's or
	// a compliance account's, or whose address an admin could have
	// chosen: one an identity provider manages, and every one whose
	// address the person never confirmed by redeeming a link mailed to it
	// (an invitation handed over, a guest's, an import, a sign-on's, an
	// address a provider changed).
	errOperatorRecovers = refused(ReasonOperatorRecovers, identity.ErrInvalidInput,
		"email: only the operator recovers this account (aiyori invite)")
	// errNoMail refuses an admin's recovery while the server sends no
	// mail: the link goes only to the account's address.
	errNoMail = refused(ReasonNoMail, identity.ErrConflict,
		"email: this server sends no mail, so only the operator recovers an account (aiyori invite)")
	// errMailFailed: the invitation's mail did not go; the delivery module
	// logs why. Nobody holds the link, which expires unused.
	errMailFailed = refused(ReasonMailFailed, identity.ErrConflict, "email: the recovery mail could not be sent; try again later")
	// errSSOOnly refuses, while the workspace is "SSO only", an invitation
	// but a guest's and an admin's recovery of a member: people get in
	// through the provider, and a new person's invitation would give them
	// a passkey.
	errSSOOnly = refused(ReasonSSOOnly, identity.ErrConflict,
		"role: while ssoOnly is on, only guests are invited and members recovered; people sign in with single sign-on")
)
