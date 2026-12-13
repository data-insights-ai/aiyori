// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// AnswerQueue enqueues the jobs of answers and of observers in a
// transaction of this store; the assistant module's River adapter
// implements it (wired in internal/app).
type AnswerQueue interface {
	EnqueueTx(ctx context.Context, tx pgx.Tx, j chat.AnswerJob) error
	EnqueueObserveTx(ctx context.Context, tx pgx.Tx, j chat.ObserveJob) error
	EnqueueStopTx(ctx context.Context, tx pgx.Tx, j answers.StopJob) error
}

// SetAnswerQueue makes the store enqueue answers on q, which a module
// implements (docs/adr/0018-feature-modules.md, "The slots"); set before
// the store serves. Until then, and without a module that answers, a
// mention of an assistant fails, since its answer would never come.
func (s *Store) SetAnswerQueue(q AnswerQueue) { s.answers = q }

// errNoAnswers is what a store without an answer queue answers.
var errNoAnswers = errors.New("chat/postgres: no answer queue")

// noAnswers is the answer queue of a store no module answers for.
type noAnswers struct{}

func (noAnswers) EnqueueTx(context.Context, pgx.Tx, chat.AnswerJob) error { return errNoAnswers }
func (noAnswers) EnqueueObserveTx(context.Context, pgx.Tx, chat.ObserveJob) error {
	return errNoAnswers
}
func (noAnswers) EnqueueStopTx(context.Context, pgx.Tx, answers.StopJob) error { return errNoAnswers }

// SetAnswer implements chat.Store.
func (s *Store) SetAnswer(ctx context.Context, id uuid.UUID, a chat.Answer) error {
	return s.q(ctx).SetAnswer(ctx, gen.SetAnswerParams{
		ID: id, AnswerState: ptr(string(a.State)), AnswerProblem: ptr(string(a.Problem)), AnswerWaitingFor: ptr(string(a.WaitingFor)),
		AnswerPlace: placeOf(a.Place), ClosedAt: schema.Time(a.ClosedAt),
	})
}

// HoldAnswer implements answers.Store.
func (s *Store) HoldAnswer(ctx context.Context, id, forID uuid.UUID) error {
	return s.q(ctx).HoldAnswer(ctx, gen.HoldAnswerParams{ID: id, HeldFor: nullable(forID)})
}

// StopAnswer implements chat.Store.
func (s *Store) StopAnswer(ctx context.Context, id uuid.UUID, problem chat.AnswerProblem, by uuid.UUID, at time.Time) error {
	return s.q(ctx).StopAnswer(ctx, gen.StopAnswerParams{ID: id, AnswerProblem: ptr(string(problem)), ClosedAt: at, StoppedBy: by})
}

// SetAnswerSteps implements chat.Store.
func (s *Store) SetAnswerSteps(ctx context.Context, id uuid.UUID, steps []chat.AnswerStep) error {
	encoded, err := json.Marshal(steps)
	if err != nil {
		return err
	}
	return s.q(ctx).SetAnswerSteps(ctx, gen.SetAnswerStepsParams{ID: id, Steps: encoded})
}

// EnqueueStop implements chat.Store.
func (s *Store) EnqueueStop(ctx context.Context, j answers.StopJob) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("chat/postgres: EnqueueStop outside InTx")
	}
	return s.answers.EnqueueStopTx(ctx, txOf(ctx), j)
}

// PlaceAnswer implements chat.Store.
func (s *Store) PlaceAnswer(ctx context.Context, id uuid.UUID, place int) (bool, error) {
	n, err := s.q(ctx).PlaceAnswer(ctx, gen.PlaceAnswerParams{ID: id, Place: placeOf(place)})
	return n > 0, err
}

// placeOf stores no place as NULL; a place is far below the int32 bound.
func placeOf(place int) pgtype.Int4 {
	return pgtype.Int4{Int32: safecast.IntToInt32(place), Valid: place > 0}
}

// PutFirstVersion implements chat.Store.
func (s *Store) PutFirstVersion(ctx context.Context, v chat.Version) error {
	return schema.Err(s.q(ctx).PutFirstVersion(ctx, gen.PutFirstVersionParams{MessageID: v.MessageID, Markdown: v.Markdown, CreatedAt: v.CreatedAt}))
}

// EnqueueAnswer implements chat.Store.
func (s *Store) EnqueueAnswer(ctx context.Context, j chat.AnswerJob) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("chat/postgres: EnqueueAnswer outside InTx")
	}
	return s.answers.EnqueueTx(ctx, txOf(ctx), j)
}

// EnqueueObserve implements chat.Store.
func (s *Store) EnqueueObserve(ctx context.Context, j chat.ObserveJob) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("chat/postgres: EnqueueObserve outside InTx")
	}
	return s.answers.EnqueueObserveTx(ctx, txOf(ctx), j)
}

// OpenAnswersBefore implements chat.Store.
func (s *Store) OpenAnswersBefore(ctx context.Context, t time.Time, limit int) ([]answers.OpenAnswer, error) {
	rows, err := s.q(ctx).OpenAnswersBefore(ctx, gen.OpenAnswersBeforeParams{CreatedAt: t, Limit: safecast.IntToInt32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]answers.OpenAnswer, len(rows))
	for i, r := range rows {
		out[i] = answers.OpenAnswer{ReplyID: r.ID, AssistantID: r.AuthorID}
	}
	return out, nil
}

// Check reports the answer queue unset by mistake; every role that builds
// the store calls it before it serves (noAnswers is the default).
func (s *Store) Check() error {
	if s.answers == nil {
		return errors.New("chat/postgres: the AnswerQueue port is nil")
	}
	return nil
}

// txOf is ctx's transaction, which River's InsertTx takes; nil outside
// one, which River refuses.
func txOf(ctx context.Context) pgx.Tx {
	tx, _ := pgxbackend.TxFromContext(ctx)
	return tx
}
