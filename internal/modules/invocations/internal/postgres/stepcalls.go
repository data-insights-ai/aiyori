// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/postgres/gen"
)

// StepCalls implements invocations.Store.
func (s *Store) StepCalls(ctx context.Context, agent uuid.UUID, since time.Time) ([]invocations.Invocation, error) {
	rows, err := s.q(ctx).StepCalls(ctx, gen.StepCallsParams{Agent: agent, Since: since})
	return all(rows, invocation), err
}

// StepQuestions implements invocations.Store.
func (s *Store) StepQuestions(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	rows, err := s.q(ctx).StepQuestions(ctx, ids)
	out := make(map[uuid.UUID]uuid.UUID, len(rows))
	for _, row := range rows {
		out[row.ID] = row.MessageID
	}
	return out, err
}

// OpenStepCalls implements invocations.Store.
func (s *Store) OpenStepCalls(ctx context.Context, message uuid.UUID) ([]invocations.Invocation, error) {
	rows, err := s.q(ctx).OpenStepCalls(ctx, &message)
	return all(rows, invocation), err
}

// AnswerStepCall implements invocations.Store.
func (s *Store) AnswerStepCall(ctx context.Context, id, answer uuid.UUID, at time.Time) (bool, error) {
	n, err := s.q(ctx).AnswerStepCall(ctx, gen.AnswerStepCallParams{Answer: answer, At: at, ID: id})
	return n > 0, err
}

// AnswerTo implements invocations.Store.
func (s *Store) AnswerTo(ctx context.Context, agent, channel, reply uuid.UUID, since time.Time) (uuid.UUID, error) {
	id, err := s.q(ctx).AnswerTo(ctx, gen.AnswerToParams{Agent: agent, Since: since, Channel: channel, Reply: reply})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, nil
	}
	return id, err
}

// LockStepCalls implements invocations.Store.
func (s *Store) LockStepCalls(ctx context.Context, agent uuid.UUID) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("invocations/postgres: the steps' lock outside a transaction")
	}
	return s.q(ctx).LockRulesExclusive(ctx, "invocations.steps:"+agent.String())
}

// LapseStepCalls implements invocations.Store.
func (s *Store) LapseStepCalls(ctx context.Context, before, at time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).LapseStepCalls(ctx, gen.LapseStepCallsParams{At: at, Before: before})
}
