// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"uuid"
)

// RuleLock names the advisory locks of what decides whether an agent that
// is no member may be asked: the workspace's switch, a conversation's
// rules (its switch, grants and yeses) and an agent's runtime. Invoke
// takes them shared, in the message's transaction, before it reads those
// rules and issues a read handle; a revocation takes the ones it changes
// exclusively, then changes them and ends the handles they gave, in one
// transaction. So an Invoke either commits first, and the revocation ends
// its handle, or waits and reads the revoked rules: no handle outlives a
// revocation. The workspace's key comes first, then the conversation's,
// then the agent's, in every transaction, so no two wait on each other.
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
func rulesLock(s HandleScope) (RuleLock, bool) {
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

// revoke runs change, when there is one, and ends the handles e scopes
// and closes their calls in one transaction, behind the exclusive lock of
// the rules e revokes, and says how many handles it ended. Run again, it
// ends what is still open: a retry after a failure never leaves a handle.
func (s *Service) revoke(ctx context.Context, e HandleEvent, change func(context.Context, Store) error) (int, error) {
	n := 0
	err := s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var err error
		n, err = s.revokeIn(ctx, tx, e, change)
		return err
	})
	return n, err
}

// lockRules takes in tx the rules' locks e's revocation changes
// (rulesLock); taking them again in the same transaction is no second
// wait.
func (s *Service) lockRules(ctx context.Context, tx Store, e HandleEvent) error {
	scope, err := e.Scope()
	if err != nil {
		return err
	}
	if l, ok := rulesLock(scope); ok {
		return tx.LockRules(ctx, l)
	}
	return nil
}

// revokeIn is revoke in the transaction tx.
func (s *Service) revokeIn(ctx context.Context, tx Store, e HandleEvent, change func(context.Context, Store) error) (int, error) {
	if err := s.lockRules(ctx, tx, e); err != nil {
		return 0, err
	}
	scope, err := e.Scope()
	if err != nil {
		return 0, err
	}
	if change != nil {
		if err := change(ctx, tx); err != nil {
			return 0, err
		}
	}
	outcome := OutcomeStopped
	if e.Reason == EndRuntimeNone || e.Reason == EndIntegrationsOff {
		outcome = OutcomeAgentUnreachable
	}
	now := s.p.Now()
	n, err := tx.EndHandles(ctx, scope, e.Reason, now)
	if err != nil {
		return 0, err
	}
	_, err = tx.CloseOpenExternal(ctx, scope, outcome, now)
	return n, err
}
