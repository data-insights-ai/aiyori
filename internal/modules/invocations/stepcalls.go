// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/stepcalls"
)

// MaxStepWait is how long a workflow's step waits for an agent that runs
// outside at most: its read handle reads no longer.
const MaxStepWait = handles.StepLifetime

// Posted is a message an agent posted (stepcalls.Posted).
type Posted = stepcalls.Posted

// StepCall is the call of agent that a workflow's step asked with
// message; false for none (stepcalls.Service.Of).
func (s *Service) StepCall(ctx context.Context, agent, message uuid.UUID) (Invocation, bool, error) {
	return s.steps.Of(ctx, agent, message)
}

// StepCallAnswered is the step's call the message p answers or answered
// (stepcalls.Service.AnsweredBy).
func (s *Service) StepCallAnswered(ctx context.Context, p Posted) (Invocation, bool, error) {
	return s.steps.AnsweredBy(ctx, p)
}

// AnswerStepCall closes a member's open call as answered by reply.
func (s *Service) AnswerStepCall(ctx context.Context, id, reply uuid.UUID) error {
	return s.steps.Answer(ctx, id, reply)
}

// StepAsked is the member agent's open call a step asked with message,
// for its webhook (stepcalls.Service.Asked).
func (s *Service) StepAsked(ctx context.Context, agent, message uuid.UUID) (Invocation, bool, error) {
	return s.steps.Asked(ctx, agent, message)
}

// EndStepCall closes the open call a step asked with message, and says
// whether there was one (stepcalls.Service.End).
func (s *Service) EndStepCall(ctx context.Context, message uuid.UUID, outcome Outcome) (bool, error) {
	return s.steps.End(ctx, message, outcome)
}
