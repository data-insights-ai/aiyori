// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package google is the module of a person's own Google work
// (docs/adr/0018-feature-modules.md): with the Google accounts they
// connected under Settings → Connectors (Google is the connectors
// module's built-in connector, which this module provides), they and
// their assistant read and change their calendars, Drive, Docs, Sheets,
// Slides and Gmail in their name. Nothing of them is stored. The
// connectors module keeps the installation's Google app with the
// people's own, and the modules that use a person's grant beyond it add
// their scopes to every sign-in (Service.AskAlso): the meetings module's
// video calls.
package google

import (
	"errors"
	"fmt"
)

// ModuleName is the module's name: its fragment and the connector its
// accounts are connections of.
const ModuleName = "google"

// The errors the service returns; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: Google, or the person's accounts, have no such thing.
	ErrNotFound = errors.New("google: not found")
	// ErrForbidden: the caller may not do this.
	ErrForbidden = errors.New("google: not allowed")
	// ErrInvalidInput: a field breaks its rule; the text names it.
	ErrInvalidInput = errors.New("google: invalid input")
	// ErrConflict: the change clashes with the current state, such as an
	// access the person did not grant.
	ErrConflict = errors.New("google: conflict")
	// ErrUnavailable: Google did not answer as it should.
	ErrUnavailable = errors.New("google: Google did not answer")
	// ErrGrantRefused: Google refused the person's token; they connect
	// the account again.
	ErrGrantRefused = errors.New("google: Google refused the connection")
)

// ErrNotConnected: the person has not connected a Google account that
// grants this, or Google refused it; they connect (again).
var ErrNotConnected = fmt.Errorf("%w: connect your Google account first, under Settings → Connectors", ErrConflict)

// IsNotConnected tells whether err means the person must connect first.
func IsNotConnected(err error) bool { return errors.Is(err, ErrNotConnected) }

// Invalid is ErrInvalidInput for field, which breaks rule.
func Invalid(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidInput, field, rule)
}

// ErrPolicy: Google refused the call although the grant holds; the
// error is ErrUnavailable too.
var ErrPolicy = errors.New("the request was refused although the grant holds; " +
	"the service may be off for this account (Meet, Drive), its API not enabled for the app, " +
	"or the file's owner may not allow downloading it")

// ErrGone: Google has no such resource (404), such as a subscription
// that lapsed; the error is ErrNotFound too.
var ErrGone = errors.New("no such resource at Google")

// ErrExists: the resource exists already (409, ALREADY_EXISTS); the
// error is ErrConflict too.
var ErrExists = errors.New("it exists at Google already")
