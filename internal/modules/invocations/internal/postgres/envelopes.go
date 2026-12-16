// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// An external call's envelope and its end (ADR 0040): its handle, a new
// token per envelope, and closing the calls that lapsed or whose agent
// became unreachable.

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/postgres/gen"
)

// HandleOf implements invocations.Store.
func (s *Store) HandleOf(ctx context.Context, invocation uuid.UUID) (invocations.Handle, bool, error) {
	rows, err := s.q(ctx).HandleOf(ctx, invocation)
	if err != nil || len(rows) == 0 {
		return invocations.Handle{}, false, err
	}
	return handle(rows[0]), true, nil
}

func handle(h gen.InvocationsHandle) invocations.Handle {
	out := invocations.Handle{InvocationID: h.InvocationID, TokenHash: h.TokenHash, ExpiresAt: h.ExpiresAt, EndedAt: timeOf(h.EndedAt)}
	if h.EndReason != nil {
		out.EndReason = invocations.EndReason(*h.EndReason)
	}
	return out
}

// RetokenHandle implements invocations.Store.
func (s *Store) RetokenHandle(ctx context.Context, invocation uuid.UUID, hash []byte) (bool, error) {
	n, err := s.q(ctx).RetokenHandle(ctx, gen.RetokenHandleParams{Invocation: invocation, Hash: hash})
	return n > 0, err
}

// Invocation implements invocations.Store.
func (s *Store) Invocation(ctx context.Context, id uuid.UUID) (invocations.Invocation, error) {
	rows, err := s.q(ctx).InvocationByID(ctx, id)
	if err != nil {
		return invocations.Invocation{}, err
	}
	if len(rows) == 0 {
		return invocations.Invocation{}, invocations.ErrNotFound
	}
	return invocation(rows[0]), nil
}

// OpenExternalOf implements invocations.Store.
func (s *Store) OpenExternalOf(ctx context.Context, message uuid.UUID) ([]invocations.Invocation, error) {
	rows, err := s.q(ctx).OpenExternalOf(ctx, &message)
	return all(rows, invocation), err
}

// CloseOpenExternal implements invocations.Store.
func (s *Store) CloseOpenExternal(ctx context.Context, scope invocations.HandleScope, outcome invocations.Outcome, at time.Time) ([]uuid.UUID, error) {
	if scope.Empty() {
		return nil, nil
	}
	o := string(outcome)
	return s.q(ctx).CloseOpenExternal(ctx, gen.CloseOpenExternalParams{
		Outcome: &o, At: at, Every: scope.Every,
		Invocation: nullID(scope.Invocation), Message: nullID(scope.Message), Agent: nullID(scope.Agent),
		Channel: nullID(scope.Channel), Asker: nullID(scope.Asker),
	})
}

// CloseLapsed implements invocations.Store.
func (s *Store) CloseLapsed(ctx context.Context, at time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).CloseLapsed(ctx, at)
}
