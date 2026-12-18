// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/notices"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// The owners' opt-ins (internal/optins) and the askers' notices
// (internal/notices).
type (
	// Envelope is an owner's opt-in to the invocation envelope.
	Envelope = runtime.Envelope
	// Notice is the host a person was last told an external agent sends to.
	Notice = notices.Notice
	// NoticeState is what the caller was told of an agent.
	NoticeState = notices.NoticeState
)

// EnvelopeVersion is the version of the invocation envelope Aiyori sends
// and an owner opts in to.
const EnvelopeVersion = runtime.EnvelopeVersion

// EnvelopeFor is the agent's opt-in, for its owner; false for none.
func (s *Service) EnvelopeFor(ctx context.Context, agent uuid.UUID) (Envelope, bool, error) {
	return s.optins.EnvelopeFor(ctx, agent)
}

// OptIn opts the agent in to the envelope of version, for its owner from
// a browser session.
func (s *Service) OptIn(ctx context.Context, agent uuid.UUID, version int) (Envelope, error) {
	return s.optins.OptIn(ctx, agent, version)
}

// OptOut withdraws the agent's opt-in, for its owner.
func (s *Service) OptOut(ctx context.Context, agent uuid.UUID) error {
	return s.optins.OptOut(ctx, agent)
}

// NoticeFor is the notice of agent for the caller.
func (s *Service) NoticeFor(ctx context.Context, agent uuid.UUID) (NoticeState, error) {
	return s.notices.NoticeFor(ctx, agent)
}

// NoticeShown records that the caller was told agent sends to host.
func (s *Service) NoticeShown(ctx context.Context, agent uuid.UUID, host string) (NoticeState, error) {
	return s.notices.NoticeShown(ctx, agent, host)
}
