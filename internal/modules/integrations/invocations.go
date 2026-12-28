// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"net/url"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// WebhooksOf is what the invocations module derives agents' runtimes
// from (Provides.Webhooks, module.Webhooks, ADR 0040), in two reads for all accounts:
// the host each account's webhook sends to, and whether the account is
// an integration's, which is never invoked without membership. An
// account with neither is left out.
func (s *Service) WebhooksOf(ctx context.Context, accounts []uuid.UUID) (map[uuid.UUID]module.Webhook, error) {
	bots, err := s.p.Store.IntegrationAccountsAmong(ctx, accounts)
	if err != nil {
		return nil, err
	}
	hooks, err := s.p.Store.AccountWebhooksOf(ctx, accounts)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]module.Webhook, len(bots)+len(hooks))
	for _, id := range bots {
		out[id] = module.Webhook{Integration: true}
	}
	for _, hook := range hooks {
		u, err := url.Parse(hook.URL)
		if err != nil {
			return nil, err
		}
		w := out[hook.AccountID]
		w.Host = u.Hostname()
		out[hook.AccountID] = w
	}
	return out, nil
}

// Invocations is the invocations module as a service account's webhook
// needs it (ADR 0040): a delivery to a member is logged as an invocation
// with trigger membership, an external agent that is no member gets its
// envelope with a read handle, an outgoing webhook's or a slash command's
// firing is an invocation of its account (Fire), and each closes once its
// delivery ended for good. Without it (WithInvocations) no delivery is
// logged and no envelope is sent.
type Invocations interface {
	Reached(ctx context.Context, id, account, asker, channel, message uuid.UUID) error
	Fire(ctx context.Context, f invocations.Firing) (bool, error)
	Removed(ctx context.Context, agent uuid.UUID) error
	ExternalOf(ctx context.Context, message uuid.UUID) ([]invocations.Invocation, error)
	Hand(ctx context.Context, id uuid.UUID) (invocations.Handed, bool, error)
	Delivered(ctx context.Context, id uuid.UUID, delivered bool) error
	Unreachable(ctx context.Context, agent uuid.UUID) error
	// StepAsked is the member agent's open call that a workflow's step asked
	// with message; false for none.
	StepAsked(ctx context.Context, agent, message uuid.UUID) (invocations.Invocation, bool, error)
}

// WithInvocations logs deliveries to agents and sends envelopes through
// inv.
func WithInvocations(inv Invocations) Option { return func(s *Service) { s.p.Invocations = inv } }

// noInvocations logs nothing and asks no external agent.
type noInvocations struct{}

func (noInvocations) Reached(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return nil
}

// Fire lets every firing out but one too deep, as the module would.
func (noInvocations) Fire(_ context.Context, f invocations.Firing) (bool, error) {
	return f.Message == (uuid.UUID{}) || !invocations.TooDeep(f.Depth), nil
}

func (noInvocations) Removed(context.Context, uuid.UUID) error { return nil }

func (noInvocations) ExternalOf(context.Context, uuid.UUID) ([]invocations.Invocation, error) {
	return nil, nil
}

func (noInvocations) Hand(context.Context, uuid.UUID) (invocations.Handed, bool, error) {
	return invocations.Handed{}, false, nil
}

func (noInvocations) Delivered(context.Context, uuid.UUID, bool) error { return nil }

func (noInvocations) Unreachable(context.Context, uuid.UUID) error { return nil }

func (noInvocations) StepAsked(context.Context, uuid.UUID, uuid.UUID) (invocations.Invocation, bool, error) {
	return invocations.Invocation{}, false, nil
}

// FireCommand logs a call of a workflow's command that works everywhere
// as an invocation of agent, its workflow's account, by asker in
// channel, as a registered command's call is (Fire): false past the chain
// of agents' depth. It stays open until CommandDelivered closes it.
func (s *Service) FireCommand(ctx context.Context, id, agent, asker, channel uuid.UUID) (bool, error) {
	return s.p.Invocations.Fire(ctx, invocations.Firing{
		ID: id, Agent: agent, Asker: asker, Channel: channel, Trigger: invocations.TriggerCommand,
	})
}

// CommandDelivered closes a command's invocation FireCommand opened:
// delivered once its call reached the service.
func (s *Service) CommandDelivered(ctx context.Context, id uuid.UUID, delivered bool) error {
	return s.p.Invocations.Delivered(ctx, id, delivered)
}
