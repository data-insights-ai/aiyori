// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package handles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// ErrNotExternal: only an open external invocation gets a read handle.
var ErrNotExternal = errors.New("invocations: only an open external invocation gets a read handle")

// Store keeps the read handles and closes the calls they read for.
type Store interface {
	IssueHandle(ctx context.Context, h Handle) error
	// HandleByHash is the handle of the token hash and its invocation;
	// refusals.ErrNotFound for none.
	HandleByHash(ctx context.Context, hash []byte) (Handle, calllog.Invocation, error)
	// CloseInvocation closes an open invocation with outcome at at; false
	// when it was closed or is none.
	CloseInvocation(ctx context.Context, id uuid.UUID, outcome calllog.Outcome, at time.Time) (bool, error)
	// CloseInvocationOfReply closes the open invocation whose reply is
	// reply with outcome at at and returns its id; false when there is none.
	CloseInvocationOfReply(ctx context.Context, reply uuid.UUID, outcome calllog.Outcome, at time.Time) (uuid.UUID, bool, error)
	// EndHandles ends the open handles of the invocations in scope at at
	// for reason, and says how many; an empty scope ends none.
	EndHandles(ctx context.Context, scope Scope, reason Reason, at time.Time) (int, error)
}

// Ports are what the handles' service needs.
type Ports struct {
	Store Store
	// InTx runs fn in one transaction, on the store of that transaction.
	InTx func(ctx context.Context, fn func(context.Context, Store) error) error
	// Random makes the tokens.
	Random io.Reader
	Now    func() time.Time
}

// Service issues, reads and ends the read handles of external calls.
type Service struct {
	p Ports
}

// New returns the service on p.
func New(p Ports) *Service { return &Service{p: p} }

// Issue makes the read handle of an open external invocation, stored by
// its hash, and returns its token, once. It ends Lifetime after the call
// started, whenever it is issued, or at until, when a workflow's step waits
// that long, StepLifetime after it at the latest.
func (s *Service) Issue(ctx context.Context, inv calllog.Invocation, until time.Time) (string, Handle, error) {
	if inv.Runtime != runtime.External || inv.Outcome != "" {
		return "", Handle{}, ErrNotExternal
	}
	token, h, err := Issue(s.p.Random, inv.ID, inv.CreatedAt)
	if err != nil {
		return "", Handle{}, err
	}
	if last := inv.CreatedAt.Add(StepLifetime); !until.IsZero() {
		h.ExpiresAt = until
		if until.After(last) {
			h.ExpiresAt = last
		}
	}
	if err := s.p.Store.IssueHandle(ctx, h); err != nil {
		return "", Handle{}, fmt.Errorf("issue read handle: %w", err)
	}
	return token, h, nil
}

// Read is the invocation whose grant token reads for call;
// refusals.ErrNotFound for a token that is none, else Check's refusal. It
// checks the grant itself; the caller reads only within it.
func (s *Service) Read(ctx context.Context, token string, call Call) (calllog.Invocation, error) {
	h, inv, err := s.p.Store.HandleByHash(ctx, Hash(token))
	if err != nil {
		return calllog.Invocation{}, err
	}
	call.Now = s.p.Now()
	if err := Check(h, inv.AgentID, !inv.ClosedAt.IsZero(), call); err != nil {
		return calllog.Invocation{}, err
	}
	return inv, nil
}

// Close closes an open invocation with outcome and ends its read handle
// in one transaction: stopped for a stopped reply, closed otherwise.
func (s *Service) Close(ctx context.Context, id uuid.UUID, outcome calllog.Outcome) error {
	if outcome == "" {
		return errors.New("invocations: closing needs an outcome")
	}
	return s.p.InTx(ctx, func(ctx context.Context, tx Store) error {
		now := s.p.Now()
		if _, err := tx.CloseInvocation(ctx, id, outcome, now); err != nil {
			return err
		}
		_, err := tx.EndHandles(ctx, Scope{Invocation: id}, closedBy(outcome), now)
		return err
	})
}

// CloseReply closes the open invocation whose reply is replyID with
// outcome and ends its read handle, in ctx's transaction (the answer's):
// nothing for a reply of none.
func (s *Service) CloseReply(ctx context.Context, replyID uuid.UUID, outcome calllog.Outcome) error {
	now := s.p.Now()
	id, ok, err := s.p.Store.CloseInvocationOfReply(ctx, replyID, outcome, now)
	if err != nil || !ok {
		return err
	}
	_, err = s.p.Store.EndHandles(ctx, Scope{Invocation: id}, closedBy(outcome), now)
	return err
}

// closedBy is why a call's handle ends as it closes with outcome.
func closedBy(outcome calllog.Outcome) Reason {
	if outcome == calllog.OutcomeStopped {
		return ReplyStopped
	}
	return ReplyClosed
}

// Presented is the invocation whose read handle the caller in ctx
// presents (identity.Principal.Invocation), as Read checks it with the
// caller's own credential: nil when it presents none, or one that does
// not read now (unknown, ended, expired, another agent's, beside
// Aiyori-Owner-Access, without a live key or grant of the agent).
func (s *Service) Presented(ctx context.Context) (*calllog.Invocation, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || p.Invocation == "" {
		return nil, nil //nolint:nilerr // no caller presents no handle
	}
	// A key or a grant was checked live for this call (ViaKey); a call
	// that reads for the owner is never combined with a handle.
	call := Call{Account: p.UserID, Live: p.ViaKey(), OwnerAccess: p.Reading != nil || p.ReadsFor != (uuid.UUID{})}
	inv, err := s.Read(ctx, p.Invocation, call)
	switch {
	case errors.Is(err, refusals.ErrNotFound), errors.Is(err, ErrWithOwnerAccess), errors.Is(err, ErrNoCredential),
		errors.Is(err, ErrEnded), errors.Is(err, ErrExpired):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return &inv, nil
}
