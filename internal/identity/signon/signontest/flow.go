// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package signontest has in-memory fakes of the sign-on ports, for the
// tests of the service and of the packages that use it.
package signontest

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// SignOnFlow is an signon.Flow that answers the last start with
// the configured person, as a provider that signs them in at once would.
type SignOnFlow struct {
	mu sync.Mutex
	// Person is who the provider says signs in (Issuer is the provider's).
	Person signon.SignOnAnswer
	// Fail makes Finish fail as an unverifiable answer does.
	Fail    bool
	started *signon.SignOnRequest
	// Clients are the clients Finish was given, secrets opened.
	Clients     []signon.SignOnClient
	usedLogouts map[string]bool
}

// Start implements signon.Flow.
func (f *SignOnFlow) Start(_ context.Context, _ signon.Browser, req signon.SignOnRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = &req
	return req.Client.Issuer + "/authorize", nil
}

// Finish implements signon.Flow.
func (f *SignOnFlow) Finish(ctx context.Context, _ signon.Browser, client signon.ClientOf) (signon.SignOnAnswer, error) {
	f.mu.Lock()
	started, person, fail := f.started, f.Person, f.Fail
	f.started = nil
	f.mu.Unlock()
	if started == nil || fail {
		return signon.SignOnAnswer{}, errors.New("signontest: no sign-on to finish")
	}
	c, err := client(ctx, started.Client.ProviderID)
	if err != nil {
		return signon.SignOnAnswer{}, err
	}
	f.mu.Lock()
	f.Clients = append(f.Clients, c)
	f.mu.Unlock()
	person.ProviderID, person.Data, person.RedirectTo = c.ProviderID, started.Data, started.RedirectTo
	if person.Issuer == "" {
		person.Issuer = c.Issuer
	}
	return person, nil
}

// Secrets is a signon.Secrets that marks what it seals; it opens only
// what it sealed for the same binding.
type Secrets struct{}

// Seal implements signon.Secrets.
func (Secrets) Seal(_ context.Context, plain []byte, binding ...string) ([]byte, error) {
	return append([]byte("sealed:"+strings.Join(binding, ",")+":"), plain...), nil
}

// Open implements signon.Secrets.
func (Secrets) Open(_ context.Context, sealed []byte, binding ...string) ([]byte, error) {
	prefix := []byte("sealed:" + strings.Join(binding, ",") + ":")
	if !bytes.HasPrefix(sealed, prefix) {
		return nil, errors.New("signontest: sealed for another binding")
	}
	return bytes.TrimPrefix(sealed, prefix), nil
}

// RotatedRetryAfter is when a "rotated:" logout token may come again.
const RotatedRetryAfter = 42 * time.Second

// UnfetchedCauseText is the unredacted text of an "unfetched:" token's cause.
const UnfetchedCauseText = "GET https://idp.example.invalid/jwks?key=s3cret: 404"

// VerifyLogout implements signon.Flow as rho-kit does: a token
// "logout:<sub>:<sid>" verifies for any client (either part may be empty),
// is used once, and admit runs after it was recorded, its refusal
// forgetting it; "rotated:..." is signed with a key not yet fetched while
// the keys were fetched moments ago (RotatedRetryAfter); "unfetched:..."
// needs keys whose fetch failed (status 404, with RotatedRetryAfter; the
// cause is not redacted, its text naming the key set URL with a secret);
// "timedout:..." needs keys whose fetch timed out (the cause wraps
// context.DeadlineExceeded, as an http.Client timeout does); anything
// else is invalid.
func (f *SignOnFlow) VerifyLogout(ctx context.Context, client signon.SignOnClient, token string, admit func(context.Context, signon.SignOnLogout) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.HasPrefix(token, "rotated:") {
		return &identity.LogoutKeysBusyError{RetryAfter: RotatedRetryAfter}
	}
	if strings.HasPrefix(token, "unfetched:") {
		unfetched := redact.WrapSafe("fetch the key set: status 404", errors.New(UnfetchedCauseText))
		return &identity.LogoutKeysBusyError{RetryAfter: RotatedRetryAfter, Cause: unfetched}
	}
	if strings.HasPrefix(token, "timedout:") {
		timedOut := redact.WrapSafe("fetch the key set: timeout", context.DeadlineExceeded)
		return &identity.LogoutKeysBusyError{RetryAfter: RotatedRetryAfter, Cause: timedOut}
	}
	parts := strings.Split(token, ":")
	if len(parts) != 3 || parts[0] != "logout" || parts[1] == "" && parts[2] == "" {
		return identity.ErrLogoutInvalid
	}
	if f.usedLogouts == nil {
		f.usedLogouts = map[string]bool{}
	}
	if f.usedLogouts[token] {
		return identity.ErrLogoutReplayed
	}
	f.usedLogouts[token] = true
	logout := signon.SignOnLogout{Issuer: client.Issuer, Subject: parts[1], SID: parts[2]}
	if err := admit(ctx, logout); err != nil {
		delete(f.usedLogouts, token)
		return err
	}
	return nil
}
