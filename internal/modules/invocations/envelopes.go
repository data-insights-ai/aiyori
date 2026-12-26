// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/envelopes"
)

// Firing is one firing of an integration: an outgoing webhook sending a
// message, or a slash command called (envelopes.Firing).
type Firing = envelopes.Firing

// Handed is an envelope's invocation with its read handle's token, shown
// once, and when the handle ends at the latest.
type Handed = envelopes.Handed

// TooDeep reports whether a message of depth may fire nothing more, as
// Fire refuses it.
func TooDeep(d int) bool { return envelopes.TooDeep(d) }

// Reached logs a delivery to the member service account of a person's
// message as the invocation id, in ctx's transaction.
func (s *Service) Reached(ctx context.Context, id, account, asker, channel, message uuid.UUID) error {
	return s.envelopes.Reached(ctx, id, account, asker, channel, message)
}

// ExternalOf are the open invocations of external agents that are no
// member, which the message asked.
func (s *Service) ExternalOf(ctx context.Context, message uuid.UUID) ([]Invocation, error) {
	return s.envelopes.ExternalOf(ctx, message)
}

// Hand gives the envelope of the invocation id a new token of its read
// handle; false for a member's delivery.
func (s *Service) Hand(ctx context.Context, id uuid.UUID) (Handed, bool, error) {
	return s.envelopes.Hand(ctx, id)
}

// Delivered closes the invocation id once its delivery ended for good.
func (s *Service) Delivered(ctx context.Context, id uuid.UUID, delivered bool) error {
	return s.envelopes.Delivered(ctx, id, delivered)
}

// Unreachable closes the open calls without membership of an external
// agent whose runtime turned none and ends their handles.
func (s *Service) Unreachable(ctx context.Context, agent uuid.UUID) error {
	return s.envelopes.Unreachable(ctx, agent)
}

// Sweep ends every external agent's handles while integrations is
// switched off, and closes as timedOut each external call whose handle
// ended or expired and a workflow step's call that outlived its run.
func (s *Service) Sweep(ctx context.Context, integrationsOn bool) error {
	return errors.Join(s.envelopes.Sweep(ctx, integrationsOn), s.steps.Lapse(ctx))
}

// Lapse closes as timedOut each external call still open whose handle
// ended or expired.
func (s *Service) Lapse(ctx context.Context) error { return s.envelopes.Lapse(ctx) }

// Fire logs an integration's firing as an invocation of its agent in
// ctx's transaction and says whether it may go out.
func (s *Service) Fire(ctx context.Context, f Firing) (bool, error) { return s.envelopes.Fire(ctx, f) }

// Removed closes the open firings of the integration whose agent is
// agent, in ctx's transaction.
func (s *Service) Removed(ctx context.Context, agent uuid.UUID) error {
	return s.envelopes.Removed(ctx, agent)
}
