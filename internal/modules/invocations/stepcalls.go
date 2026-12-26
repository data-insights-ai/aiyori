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

// StepCall is the call of a workflow's step by its effect; false for none
// (stepcalls.Service.Of).
func (s *Service) StepCall(ctx context.Context, id uuid.UUID) (Invocation, bool, error) {
	return s.steps.Of(ctx, id)
}

// StepQuestions are the messages with which steps asked the calls ids, by
// call.
func (s *Service) StepQuestions(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	return s.p.Store.StepQuestions(ctx, ids)
}

// StepCallAnswered is the step's call the message p answers or answered
// (stepcalls.Service.AnsweredBy).
func (s *Service) StepCallAnswered(ctx context.Context, p Posted) (Invocation, bool, error) {
	return s.steps.AnsweredBy(ctx, p)
}

// AnswerStepCall closes an open call as answered by reply; false when it
// closed meanwhile.
func (s *Service) AnswerStepCall(ctx context.Context, id, reply uuid.UUID) (bool, error) {
	return s.steps.Answer(ctx, id, reply)
}

// StepAsked is the member agent's open call a step asked with message,
// for its webhook (stepcalls.Service.Asked).
func (s *Service) StepAsked(ctx context.Context, agent, message uuid.UUID) (Invocation, bool, error) {
	return s.steps.Asked(ctx, agent, message)
}

// EndStepCall closes a step's call, and says whether there is one
// (stepcalls.Service.End).
func (s *Service) EndStepCall(ctx context.Context, id uuid.UUID, outcome Outcome) (bool, error) {
	return s.steps.End(ctx, id, outcome)
}
