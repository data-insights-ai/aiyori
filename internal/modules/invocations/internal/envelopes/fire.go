// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package envelopes

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/depth"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/limits"
)

// Firing is one firing of an integration (ADR 0040, step 3): an outgoing
// webhook sending a message, or a slash command called. Its agent is the
// integration's account, of runtime none.
type Firing struct {
	ID, Agent, Asker, Channel uuid.UUID
	// Message is the message an outgoing webhook sends; zero for a
	// command, which no message asks.
	Message uuid.UUID
	Trigger calllog.Trigger
	// Depth is the message's (chat.Message.AgentDepth). A command has no
	// message, so Fire takes the depth a message of its asker would have.
	Depth int
}

// Fire logs f as an invocation of the integration's agent in ctx's
// transaction and says whether it may go out. It is limited in hops like
// every invocation; past chat.MaxAgentDepth it is logged closed as
// refused and false. Like a delivery to a member it is not capped (the
// caps' uncapped triggers) and sends no envelope: it reads its payload as
// the member it posts as, and stays open until its delivery ends
// (Delivered).
func (s *Service) Fire(ctx context.Context, f Firing) (bool, error) {
	if f.Trigger != calllog.TriggerOutgoingWebhook && f.Trigger != calllog.TriggerCommand {
		return false, fmt.Errorf("invocations: %q is no integration's trigger", f.Trigger)
	}
	if f.Message == (uuid.UUID{}) {
		d, err := s.askerDepth(ctx, f.Asker, f.Channel)
		if err != nil {
			return false, err
		}
		f.Depth = d
	}
	rt, _, err := s.p.Describe(ctx, f.Agent)
	if err != nil {
		return false, err
	}
	inv := calllog.Invocation{
		ID: f.ID, AgentID: f.Agent, AskerID: f.Asker, ChannelID: f.Channel, MessageID: f.Message, Member: true,
		Trigger: f.Trigger, Grant: grants.Grant{Reach: grants.Message}, Runtime: rt, CreatedAt: s.p.Now(),
	}
	refused := false
	inv.Hops, err = depth.Next(f.Depth)
	if err == nil {
		// The uncapped path: an integration's triggers take no token.
		_, err = s.p.Caps.Allow(ctx, string(f.Trigger), f.Asker, f.Agent, f.Channel)
	}
	switch {
	case errors.Is(err, depth.ErrTooDeep), errors.Is(err, limits.ErrCapped):
		refused = true
		inv.Hops = f.Depth + 1
		inv.Grant, inv.Outcome, inv.ClosedAt = grants.Grant{Reach: grants.IDs}, calllog.OutcomeRefused, inv.CreatedAt
	case err != nil:
		return false, err
	}
	if err := s.p.Store.OpenInvocation(ctx, inv); err != nil {
		return false, fmt.Errorf("log the firing: %w", err)
	}
	return !refused, nil
}

// Removed closes the open firings of the integration whose agent is
// agent, as agentUnreachable, in ctx's transaction (the one that removes
// the integration): its queued deliveries go with it, so nothing else
// closes them, and open they would raise the depth of its messages.
func (s *Service) Removed(ctx context.Context, agent uuid.UUID) error {
	if agent == (uuid.UUID{}) {
		return errors.New("invocations: no agent to close the firings of")
	}
	_, err := s.p.Store.CloseOpenOf(ctx, agent, calllog.OutcomeAgentUnreachable, s.p.Now())
	return err
}

// TooDeep reports whether a message of depth may fire nothing more, as
// Fire refuses it, for a caller that decides before it logs the firing.
func TooDeep(d int) bool {
	_, err := depth.Next(d)
	return err != nil
}

// askerDepth is the depth a message of asker in channel would have: 0 for
// a person's, else what its open calls there give (Ports.Depth). An
// account identity does not know counts as an agent's.
func (s *Service) askerDepth(ctx context.Context, asker, channel uuid.UUID) (int, error) {
	if s.p.Kinds == nil {
		return 0, errors.New("invocations: built without identity's accounts")
	}
	kinds, err := s.p.Kinds.Kinds(ctx, []uuid.UUID{asker})
	if err != nil {
		return 0, err
	}
	return s.p.Depth(ctx, asker, kinds[asker] != identity.KindPerson, channel)
}
