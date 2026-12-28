// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package envelopes

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// Integrations delivers to agents' webhooks (docs/explanation/agents.md, "The runtime"): a
// member's today's payload, logged here as an invocation with trigger
// membership and not capped, and an external agent that is no member its
// envelope with a read handle.

// Reached logs a delivery to the member service account of a person's
// message as the invocation id, in ctx's transaction (the delivery's):
// trigger membership, read as a member, not capped. It stays open until
// the delivery ends (Delivered).
func (s *Service) Reached(ctx context.Context, id, account, asker, channel, message uuid.UUID) error {
	rt, host, err := s.p.Describe(ctx, account)
	if err != nil {
		return err
	}
	return s.p.Store.OpenInvocation(ctx, calllog.Invocation{
		ID: id, AgentID: account, AskerID: asker, ChannelID: channel, MessageID: message, Member: true,
		// A person's message: one hop.
		Trigger: calllog.TriggerMembership, Hops: 1, Grant: grants.Grant{Reach: grants.Conversation}, Runtime: rt, Host: host,
		CreatedAt: s.p.Now(),
	})
}

// ExternalOf are the open invocations of external agents that are no
// member, which the message asked: each gets its envelope.
func (s *Service) ExternalOf(ctx context.Context, message uuid.UUID) ([]calllog.Invocation, error) {
	return s.p.Store.OpenExternalOf(ctx, message)
}

// Handed is an envelope's invocation with its read handle's token, shown
// once, and when the handle ends at the latest.
type Handed struct {
	calllog.Invocation
	Token     string
	ExpiresAt time.Time
}

// Hand gives the envelope of the invocation id a new token of its read
// handle, which the call got when it opened (the chat port's Invoke) and
// which keeps the end it got then: every event that ends handles reached
// it even before the first envelope. False for a member's delivery, which
// sends today's payload; handles.ErrNotExternal once the invocation
// closed, for any other or for one without a handle; handles.ErrEnded
// once its handle ended, handles.ErrExpired past its end.
func (s *Service) Hand(ctx context.Context, id uuid.UUID) (Handed, bool, error) {
	inv, err := s.p.Store.Invocation(ctx, id)
	switch {
	case err != nil:
		return Handed{}, false, err
	case inv.Member:
		return Handed{}, false, nil
	case inv.Runtime != runtime.External || inv.Outcome != "":
		return Handed{}, false, handles.ErrNotExternal
	}
	h, ok, err := s.p.Store.HandleOf(ctx, id)
	switch {
	case err != nil:
		return Handed{}, false, err
	case !ok:
		return Handed{}, false, handles.ErrNotExternal
	case !h.EndedAt.IsZero():
		return Handed{}, false, handles.ErrEnded
	case !h.ExpiresAt.After(s.p.Now()):
		return Handed{}, false, handles.ErrExpired
	}
	token, fresh, err := handles.Issue(s.p.Random, id, inv.CreatedAt)
	if err != nil {
		return Handed{}, false, err
	}
	ok, err = s.p.Store.RetokenHandle(ctx, id, fresh.TokenHash)
	switch {
	case err != nil:
		return Handed{}, false, fmt.Errorf("renew read handle: %w", err)
	case !ok:
		return Handed{}, false, handles.ErrEnded
	}
	return Handed{Invocation: inv, Token: token, ExpiresAt: h.ExpiresAt}, true, nil
}

// Unreachable closes the open calls without membership of an external
// agent whose runtime turned none (its webhook removed, its owner's
// opt-out) as agentUnreachable and ends their handles, in one
// transaction.
func (s *Service) Unreachable(ctx context.Context, agent uuid.UUID) error {
	if agent == (uuid.UUID{}) {
		return errors.New("invocations: no agent to close the calls of")
	}
	_, err := s.p.End(ctx, handles.Event{Reason: handles.RuntimeNone, Agent: agent})
	return err
}

// Sweep ends every external agent's handles while integrations is
// switched off, and closes as timedOut each external call still open
// whose handle ended or expired (ADR 0040).
func (s *Service) Sweep(ctx context.Context, integrationsOn bool) error {
	if !integrationsOn {
		if _, err := s.p.End(ctx, handles.Event{Reason: handles.IntegrationsOff}); err != nil {
			return err
		}
	}
	return s.Lapse(ctx)
}

// Lapse closes as timedOut each external call still open whose handle
// ended or expired.
func (s *Service) Lapse(ctx context.Context) error {
	_, err := s.p.Store.CloseLapsed(ctx, s.p.Now())
	return err
}

// Delivered closes the invocation id once its delivery ended for good:
// a member's as delivered or failed; an external agent's, whose envelope
// never arrived, as agentUnreachable with its handle. A delivered
// envelope leaves the invocation open for the agent's answer, and so does
// a member's delivery that a workflow's step waits on.
func (s *Service) Delivered(ctx context.Context, id uuid.UUID, delivered bool) error {
	inv, err := s.p.Store.Invocation(ctx, id)
	if errors.Is(err, refusals.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case inv.Trigger == calllog.TriggerWorkflow && delivered:
		return nil
	case inv.Trigger == calllog.TriggerWorkflow:
		return s.p.Close(ctx, id, calllog.OutcomeAgentUnreachable)
	case inv.Member && delivered:
		return s.p.Close(ctx, id, calllog.OutcomeDelivered)
	case inv.Member:
		return s.p.Close(ctx, id, calllog.OutcomeFailed)
	case !delivered:
		return s.p.Close(ctx, id, calllog.OutcomeAgentUnreachable)
	}
	return nil
}
