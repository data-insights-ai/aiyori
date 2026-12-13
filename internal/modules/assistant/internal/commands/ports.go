// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package commands

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Live tells the browsers of a person that one of their command answers
// changed: an event with its id only, on user:<id>, through the outbox,
// which the api's relay publishes. internal/app answers it.
type Live interface {
	CommandAnswerUpdated(ctx context.Context, userID, answerID uuid.UUID) error
}

// CommandQueue hands a started command's run to the work role, which
// answers it (internal/modules/assistant/internal/commands/jobs).
type CommandQueue interface {
	EnqueueCommand(ctx context.Context, runID uuid.UUID) error
}

// CommandRuns are the runs as the work role needs them for commands: one
// by its id (ErrNotFound for none), and the open ones started before a
// time, for the sweep.
type CommandRuns interface {
	runs.Runs
	CommandRun(ctx context.Context, id uuid.UUID) (runs.Run, error)
	OpenCommandRuns(ctx context.Context, before time.Time) ([]uuid.UUID, error)
}
