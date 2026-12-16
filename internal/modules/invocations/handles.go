// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/depth"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
)

// HandleLifetime is how long a read handle reads at most.
const HandleLifetime = handles.Lifetime

// EndReason is why read handles ended early; the events are the
// handles package's constants, re-exported here.
type EndReason = handles.Reason

// The events that end read handles (ADR 0040, "The read handle").
const (
	EndReplyClosed      = handles.ReplyClosed
	EndReplyStopped     = handles.ReplyStopped
	EndAskerDisabled    = handles.AskerDisabled
	EndAskerErased      = handles.AskerErased
	EndAskerLeft        = handles.AskerLeft
	EndMentionDeleted   = handles.MentionDeleted
	EndMentionEdited    = handles.MentionEdited
	EndPolicyOff        = handles.PolicyOff
	EndConsentWithdrawn = handles.ConsentWithdrawn
	EndWorkspaceOff     = handles.WorkspaceOff
	EndConversationOff  = handles.ConversationOff
	EndAgentDisabled    = handles.AgentDisabled
	EndAccessRevoked    = handles.AccessRevoked
	EndOwnerChanged     = handles.OwnerChanged
	EndOwnerLeft        = handles.OwnerLeft
	EndIntegrationsOff  = handles.IntegrationsOff
	EndRuntimeNone      = handles.RuntimeNone
)

// HandleScope is which open handles an event ends.
type HandleScope = handles.Scope

// HandleEvent is something that ends read handles, with the ids its
// reason is scoped by.
type HandleEvent = handles.Event

// HandleCall is the call a read handle is presented with.
type HandleCall = handles.Call

// Why a read handle does not read, and why none is issued.
var (
	ErrNotFound        = errors.New("invocations: not found")
	ErrNotExternal     = errors.New("invocations: only an open external invocation gets a read handle")
	ErrWithOwnerAccess = handles.ErrWithOwnerAccess
	ErrNoCredential    = handles.ErrNoCredential
	ErrHandleEnded     = handles.ErrEnded
	ErrHandleExpired   = handles.ErrExpired
)

// Issue makes the read handle of an open external invocation, stored by
// its hash, and returns its token, once. It ends HandleLifetime after the
// call started, whenever it is issued.
func (s *Service) Issue(ctx context.Context, inv Invocation) (string, Handle, error) {
	if inv.Runtime != RuntimeExternal || inv.Outcome != "" {
		return "", Handle{}, ErrNotExternal
	}
	token, h, err := handles.Issue(s.p.Random, inv.ID, inv.CreatedAt)
	if err != nil {
		return "", Handle{}, err
	}
	if err := s.p.Store.IssueHandle(ctx, h); err != nil {
		return "", Handle{}, fmt.Errorf("issue read handle: %w", err)
	}
	return token, h, nil
}

// Read is the invocation whose grant token reads for call; ErrNotFound
// for a token that is none, else handles.Check's refusal. It checks the
// grant itself; the caller reads only within it.
func (s *Service) Read(ctx context.Context, token string, call HandleCall) (Invocation, error) {
	h, inv, err := s.p.Store.HandleByHash(ctx, handles.Hash(token))
	if err != nil {
		return Invocation{}, err
	}
	call.Now = s.p.Now()
	if err := handles.Check(h, inv.AgentID, !inv.ClosedAt.IsZero(), call); err != nil {
		return Invocation{}, err
	}
	return inv, nil
}

// End ends at once the read handles the event scopes and closes their
// calls in one transaction, and says how many handles it ended. A call
// closes even before its envelope went out, so no envelope goes after
// the event (Hand refuses a closed call): as agentUnreachable when the
// agent can no longer be reached (its runtime none, integrations off),
// as stopped for every other event.
func (s *Service) End(ctx context.Context, e HandleEvent) (int, error) {
	scope, err := e.Scope()
	if err != nil {
		return 0, err
	}
	outcome := OutcomeStopped
	if e.Reason == EndRuntimeNone || e.Reason == EndIntegrationsOff {
		outcome = OutcomeAgentUnreachable
	}
	n := 0
	err = s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		now := s.p.Now()
		if n, err = tx.EndHandles(ctx, scope, e.Reason, now); err != nil {
			return err
		}
		_, err := tx.CloseOpenExternal(ctx, scope, outcome, now)
		return err
	})
	return n, err
}

// Close closes an open invocation with outcome and ends its read handle
// in one transaction: stopped for a stopped reply, closed otherwise.
func (s *Service) Close(ctx context.Context, id uuid.UUID, outcome Outcome) error {
	if outcome == "" {
		return errors.New("invocations: closing needs an outcome")
	}
	reason := EndReplyClosed
	if outcome == OutcomeStopped {
		reason = EndReplyStopped
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		now := s.p.Now()
		if _, err := tx.CloseInvocation(ctx, id, outcome, now); err != nil {
			return err
		}
		_, err := tx.EndHandles(ctx, HandleScope{Invocation: id}, reason, now)
		return err
	})
}

// MessageDepth is the depth of a message by author in channel: 0 for a
// person's, for an agent's the highest hops of its open invocations
// there and at least 1.
func (s *Service) MessageDepth(ctx context.Context, author uuid.UUID, byAgent bool, channel uuid.UUID) (int, error) {
	if !byAgent {
		return 0, nil
	}
	hops, err := s.p.Store.OpenHops(ctx, author, channel)
	return depth.OfMessage(true, hops), err
}

// CloseReply closes the open invocation whose reply is replyID with
// outcome and ends its read handle, in ctx's transaction (the answer's):
// nothing for a reply of none.
func (s *Service) CloseReply(ctx context.Context, replyID uuid.UUID, outcome Outcome) error {
	now := s.p.Now()
	id, ok, err := s.p.Store.CloseInvocationOfReply(ctx, replyID, outcome, now)
	if err != nil || !ok {
		return err
	}
	reason := EndReplyClosed
	if outcome == OutcomeStopped {
		reason = EndReplyStopped
	}
	_, err = s.p.Store.EndHandles(ctx, HandleScope{Invocation: id}, reason, now)
	return err
}

// Presented is the invocation whose read handle the caller in ctx
// presents (identity.Principal.Invocation), as Read checks it with the
// caller's own credential: nil when it presents none, or one that does
// not read now (unknown, ended, expired, another agent's, beside
// Aiyori-Owner-Access, without a live key or grant of the agent).
func (s *Service) Presented(ctx context.Context) (*Invocation, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || p.Invocation == "" {
		return nil, nil //nolint:nilerr // no caller presents no handle
	}
	// A key or a grant was checked live for this call (ViaKey); a call
	// that reads for the owner is never combined with a handle.
	call := HandleCall{Account: p.UserID, Live: p.ViaKey(), OwnerAccess: p.Reading != nil || p.ReadsFor != (uuid.UUID{})}
	inv, err := s.Read(ctx, p.Invocation, call)
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrWithOwnerAccess), errors.Is(err, ErrNoCredential),
		errors.Is(err, ErrHandleEnded), errors.Is(err, ErrHandleExpired):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return &inv, nil
}
