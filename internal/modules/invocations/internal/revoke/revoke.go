// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package revoke takes access away (docs/explanation/agents.md, "The read handle"): a
// change of the rules, the end of the read handles it gave and the close
// of their calls, in one transaction behind the rules' advisory locks
// (RuleLock). The rules, the opt-ins and the module's events reach it
// with the change they make; it knows no rule itself.
package revoke

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
)

// RuleLock names the advisory locks of what decides whether an agent that
// is no member may be asked: the workspace's switch, a conversation's
// rules (its switch, grants and yeses) and an agent's runtime. The chat
// port's Invoke takes them shared, in the message's transaction, before
// it reads those rules and issues a read handle; a revocation takes the
// ones it changes exclusively, then changes them and ends the handles
// they gave, in one transaction. So an Invoke either commits first, and
// the revocation ends its handle, or waits and reads the revoked rules: no
// handle outlives a revocation. The workspace's key comes first, then the
// conversation's, then the agent's, in every transaction, so no two wait
// on each other.
type RuleLock struct {
	Channel, Agent uuid.UUID
	// Exclusive: a revocation's; shared otherwise. A revocation of a
	// conversation's or an agent's rules takes the workspace's key
	// shared and only its own exclusively.
	Exclusive bool
}

// LockKey is one advisory lock of a RuleLock.
type LockKey struct {
	Name      string
	Exclusive bool
}

// Keys are the locks l takes, in the order every transaction takes them.
func (l RuleLock) Keys() []LockKey {
	narrow := l.Channel != (uuid.UUID{}) || l.Agent != (uuid.UUID{})
	keys := []LockKey{{Name: "invocations.rules", Exclusive: l.Exclusive && !narrow}}
	for _, id := range []uuid.UUID{l.Channel, l.Agent} {
		if id != (uuid.UUID{}) {
			keys = append(keys, LockKey{Name: "invocations.rules:" + id.String(), Exclusive: l.Exclusive})
		}
	}
	return keys
}

// rulesLock is the exclusive lock of the rules an event revokes: every
// rule for one that ends every handle (the workspace's switch,
// integrations off), the conversation's and the agent's for one scoped by
// them alone. An event of one call, message or asker changes no rule and
// takes none.
func rulesLock(s handles.Scope) (RuleLock, bool) {
	switch {
	case s.Every:
		return RuleLock{Exclusive: true}, true
	case s.Invocation != (uuid.UUID{}), s.Message != (uuid.UUID{}), s.Asker != (uuid.UUID{}):
		return RuleLock{}, false
	case s.Channel != (uuid.UUID{}), s.Agent != (uuid.UUID{}):
		return RuleLock{Channel: s.Channel, Agent: s.Agent, Exclusive: true}, true
	}
	return RuleLock{}, false
}

// Store takes the rules' locks, ends the handles and closes their calls.
type Store interface {
	// LockRules takes the advisory locks of the rules l names until the
	// transaction ends (RuleLock), and refuses outside one.
	LockRules(ctx context.Context, l RuleLock) error
	// EndHandles ends the open handles of the invocations in scope at at
	// for reason, and says how many; an empty scope ends none.
	EndHandles(ctx context.Context, scope handles.Scope, reason handles.Reason, at time.Time) (int, error)
	// CloseOpenExternal closes with outcome the open invocations without
	// membership of external agents in scope, as EndHandles scopes their
	// handles; an empty scope closes none.
	CloseOpenExternal(ctx context.Context, scope handles.Scope, outcome calllog.Outcome, at time.Time) ([]uuid.UUID, error)
}

// Ports are what a revocation needs: InTx runs fn in one transaction, on
// the store T of that transaction, which the change of the caller writes
// to as well.
type Ports[T Store] struct {
	InTx func(ctx context.Context, fn func(context.Context, T) error) error
	Now  func() time.Time
}

// Service revokes in transactions of the store T.
type Service[T Store] struct {
	p Ports[T]
}

// New returns the revocations on p.
func New[T Store](p Ports[T]) *Service[T] { return &Service[T]{p: p} }

// Revoking runs fn in one transaction, behind the exclusive lock of the
// rules e revokes, on that transaction's store; end, which fn calls after
// its change, ends the handles e scopes and closes their calls there and
// says how many handles it ended. A call closes even before its envelope
// went out, so no envelope goes after the event: as agentUnreachable when
// the agent can no longer be reached (its runtime none, integrations
// off), as stopped for every other event. Run again, it ends what is
// still open: a retry after a failure never leaves a handle.
func (s *Service[T]) Revoking(ctx context.Context, e handles.Event, fn func(ctx context.Context, tx T, end func(context.Context) (int, error)) error) error {
	scope, err := e.Scope()
	if err != nil {
		return err
	}
	return s.p.InTx(ctx, func(ctx context.Context, tx T) error {
		if l, ok := rulesLock(scope); ok {
			if err := tx.LockRules(ctx, l); err != nil {
				return err
			}
		}
		return fn(ctx, tx, func(ctx context.Context) (int, error) { return s.end(ctx, tx, scope, e.Reason) })
	})
}

// Revoke ends at once the handles e scopes and closes their calls, with
// no change of the rules (Revoking), and says how many handles it ended.
func (s *Service[T]) Revoke(ctx context.Context, e handles.Event) (int, error) {
	n := 0
	err := s.Revoking(ctx, e, func(ctx context.Context, _ T, end func(context.Context) (int, error)) error {
		var err error
		n, err = end(ctx)
		return err
	})
	return n, err
}

// end ends in tx the handles in scope for reason and closes their calls.
func (s *Service[T]) end(ctx context.Context, tx T, scope handles.Scope, reason handles.Reason) (int, error) {
	outcome := calllog.OutcomeStopped
	if reason == handles.RuntimeNone || reason == handles.IntegrationsOff {
		outcome = calllog.OutcomeAgentUnreachable
	}
	now := s.p.Now()
	n, err := tx.EndHandles(ctx, scope, reason, now)
	if err != nil {
		return 0, err
	}
	_, err = tx.CloseOpenExternal(ctx, scope, outcome, now)
	return n, err
}
