// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package handles is the read handle of an external invocation (docs/explanation/agents.md, "The read handle"): a token bound to one invocation that an
// agent adds to its own live credential to read within the invocation's
// grant, until it expires, the reply closes or one of the events that
// end it.
package handles

import (
	"errors"
	"io"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/security/v2/apikey"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Lifetime is how long a handle reads from the envelope at most;
// StepLifetime one of a call a workflow's step waits for, which lives until
// the step's deadline.
const (
	Lifetime     = 15 * time.Minute
	StepLifetime = 7 * 24 * time.Hour
)

// Handle is the read handle of an invocation, by its token's hash; it
// ended early at EndedAt for EndReason.
type Handle struct {
	InvocationID uuid.UUID
	TokenHash    []byte
	ExpiresAt    time.Time
	EndedAt      time.Time
	EndReason    Reason
}

// Issue returns a new handle of the invocation and its token, which is
// handed to the agent once and never stored: only its hash is.
func Issue(random io.Reader, invocation uuid.UUID, now time.Time) (string, Handle, error) {
	token, hash, err := identity.NewToken(random)
	if err != nil {
		return "", Handle{}, err
	}
	return token, Handle{InvocationID: invocation, TokenHash: hash, ExpiresAt: now.Add(Lifetime)}, nil
}

// Hash is how a presented token is looked up: as every token of ours is
// stored.
func Hash(token string) []byte {
	sum := apikey.Hash(token)
	return sum[:]
}

// Why a handle does not read.
var (
	ErrWithOwnerAccess = errors.New("invocations: a call carries a read handle or Aiyori-Owner-Access, not both")
	ErrNoCredential    = errors.New("invocations: a read handle reads only with a live credential of its agent")
	ErrEnded           = errors.New("invocations: the read handle ended")
	ErrExpired         = errors.New("invocations: the read handle expired")
)

// Call is the call a handle is presented with: the account of its API key
// or OAuth grant and whether that credential is live now, and whether it
// also carries Aiyori-Owner-Access.
type Call struct {
	Account     uuid.UUID
	Live        bool
	OwnerAccess bool
	Now         time.Time
}

// Check says whether h reads for call, h being the handle of an
// invocation of agent whose reply closed when closed: never with the
// owner's handle into a union of both, only with a live credential of
// the agent itself, never after it ended or expired or past the reply's
// close.
func Check(h Handle, agent uuid.UUID, closed bool, call Call) error {
	switch {
	case call.OwnerAccess:
		return ErrWithOwnerAccess
	case !call.Live || call.Account != agent || agent == (uuid.UUID{}):
		return ErrNoCredential
	case !h.EndedAt.IsZero() || closed:
		return ErrEnded
	case !call.Now.Before(h.ExpiresAt):
		return ErrExpired
	}
	return nil
}
