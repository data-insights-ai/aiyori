// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
)

// Integrations delivers to agents' webhooks (ADR 0040, "The runtime"): a
// member's today's payload, logged here as an invocation with trigger
// membership and not capped, and an external agent that is no member its
// envelope with a read handle.

// Reached logs a delivery to the member service account of a person's
// message as the invocation id, in ctx's transaction (the delivery's):
// trigger membership, read as a member, not capped. It stays open until
// the delivery ends (Delivered).
func (s *Service) Reached(ctx context.Context, id, account, asker, channel, message uuid.UUID) error {
	d, err := s.Describe(ctx, account, identity.KindService)
	if err != nil {
		return err
	}
	return s.p.Store.OpenInvocation(ctx, Invocation{
		ID: id, AgentID: account, AskerID: asker, ChannelID: channel, MessageID: message, Member: true,
		// A person's message: one hop.
		Trigger: TriggerMembership, Hops: 1, Grant: Grant{Reach: ReachConversation}, Runtime: d.Runtime, Host: d.Host,
		CreatedAt: s.p.Now(),
	})
}

// ExternalOf are the open invocations of external agents that are no
// member, which the message asked: each gets its envelope.
func (s *Service) ExternalOf(ctx context.Context, message uuid.UUID) ([]Invocation, error) {
	return s.p.Store.OpenExternalOf(ctx, message)
}

// Handed is an envelope's invocation with its read handle's token, shown
// once, and when the handle ends at the latest.
type Handed struct {
	Invocation
	Token     string
	ExpiresAt time.Time
}

// Hand gives the envelope of the invocation id its read handle: a new one
// for the first envelope, a new token for the same handle, which keeps
// its expiry, for a retried one. False for a member's delivery, which
// sends today's payload; ErrNotExternal once the invocation closed or
// for any other, ErrHandleEnded once its handle ended.
func (s *Service) Hand(ctx context.Context, id uuid.UUID) (Handed, bool, error) {
	inv, err := s.p.Store.Invocation(ctx, id)
	switch {
	case err != nil:
		return Handed{}, false, err
	case inv.Member:
		return Handed{}, false, nil
	}
	h, ok, err := s.p.Store.HandleOf(ctx, id)
	if err != nil {
		return Handed{}, false, err
	}
	if !ok {
		token, issued, err := s.Issue(ctx, inv)
		return Handed{Invocation: inv, Token: token, ExpiresAt: issued.ExpiresAt}, true, err
	}
	if inv.Runtime != RuntimeExternal || inv.Outcome != "" {
		return Handed{}, false, ErrNotExternal
	}
	token, fresh, err := handles.Issue(s.p.Random, id, s.p.Now())
	if err != nil {
		return Handed{}, false, err
	}
	ok, err = s.p.Store.RetokenHandle(ctx, id, fresh.TokenHash)
	switch {
	case err != nil:
		return Handed{}, false, fmt.Errorf("renew read handle: %w", err)
	case !ok:
		return Handed{}, false, ErrHandleEnded
	}
	return Handed{Invocation: inv, Token: token, ExpiresAt: h.ExpiresAt}, true, nil
}

// Delivered closes the invocation id once its delivery ended for good:
// a member's as delivered or failed; an external agent's, whose envelope
// never arrived, as agentUnreachable with its handle. A delivered
// envelope leaves the invocation open for the agent's answer.
func (s *Service) Delivered(ctx context.Context, id uuid.UUID, delivered bool) error {
	inv, err := s.p.Store.Invocation(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case inv.Member && delivered:
		return s.Close(ctx, id, OutcomeDelivered)
	case inv.Member:
		return s.Close(ctx, id, OutcomeFailed)
	case !delivered:
		return s.Close(ctx, id, OutcomeAgentUnreachable)
	}
	return nil
}
