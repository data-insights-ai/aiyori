// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// SetAsked implements workflows.AskStore: under the ask's rows' locks,
// those not in people go, the new ones come, and each changed person is
// told.
func (s *Store) SetAsked(ctx context.Context, a workflows.Asked, people []uuid.UUID) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		// The run's lock orders the changes of one ask's people.
		if _, err := s.q(ctx).RunForUpdate(ctx, a.RunID); err != nil {
			return err
		}
		return s.setAsked(ctx, a, people)
	})
}

// NoteQuestion implements workflows.AskStore; the run's lock has the
// second of two jobs find the first one's.
func (s *Store) NoteQuestion(ctx context.Context, a workflows.Asked, people, before []uuid.UUID) (uuid.UUID, error) {
	id := a.MessageID
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		if _, err := s.q(ctx).RunForUpdate(ctx, a.RunID); err != nil {
			return err
		}
		noted, err := s.Questions(ctx, a.RunID, a.EffectID)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(noted, func(n uuid.UUID) bool { return a.SameQuestion(n) && !slices.Contains(before, n) }); i >= 0 {
			id = noted[i]
			return nil
		}
		return s.setAsked(ctx, a, people)
	})
	return id, err
}

// setAsked is SetAsked in the transaction that holds the run.
func (s *Store) setAsked(ctx context.Context, a workflows.Asked, people []uuid.UUID) error {
	q := s.q(ctx)
	before, err := q.AskedPeople(ctx, a.MessageID)
	if err != nil {
		return err
	}
	gone := slices.DeleteFunc(slices.Clone(before), func(id uuid.UUID) bool { return slices.Contains(people, id) })
	if len(gone) > 0 {
		if err := q.DeleteAsked(ctx, gen.DeleteAskedParams{MessageID: a.MessageID, People: gone}); err != nil {
			return err
		}
	}
	changed := gone
	for _, person := range people {
		if slices.Contains(before, person) {
			continue
		}
		err := q.InsertAsked(ctx, gen.InsertAskedParams{
			MessageID: a.MessageID, PersonID: person, RunID: a.RunID, ChannelID: a.ChannelID, ThreadRootID: nullable(a.ThreadRootID),
			AccountID: a.AccountID, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt, EffectID: nullable(a.EffectID),
		})
		if err != nil {
			return err
		}
		changed = append(changed, person)
	}
	return s.tellChanged(ctx, a.MessageID, changed)
}

// tellChanged writes waiting.EventChanged to each person for whom what
// waits changed, with the proposal's id (an ask's message, a version's
// Unconfirmed).
func (s *Store) tellChanged(ctx context.Context, messageID uuid.UUID, people []uuid.UUID) error {
	payload, err := json.Marshal(map[string]string{"type": waiting.EventChanged, "proposalId": messageID.String()}, json.Deterministic(true))
	if err != nil {
		return err
	}
	for _, person := range people {
		if err := s.events.Write(ctx, outbox.Live(chat.UserTopic(person), waiting.EventChanged, payload)); err != nil {
			return err
		}
	}
	return nil
}

// Questions implements workflows.AskStore.
func (s *Store) Questions(ctx context.Context, runID, effectID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).QuestionsOf(ctx, gen.QuestionsOfParams{RunID: runID, EffectID: effectID})
}

// AskedOf implements workflows.AskStore.
func (s *Store) AskedOf(
	ctx context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int,
) ([]workflows.Asked, error) {
	if afterAt.IsZero() {
		afterAt = time.Unix(0, 0)
	}
	rows, err := s.q(ctx).AskedOf(ctx, gen.AskedOfParams{
		PersonID: person, ChannelID: channelID, AfterAt: afterAt, AfterID: afterID, RowLimit: safecast.IntToInt32(limit),
	})
	out := make([]workflows.Asked, len(rows))
	for i, r := range rows {
		out[i] = asked(gen.AskedOneRow(r))
	}
	return out, err
}

// AskedOne implements workflows.AskStore.
func (s *Store) AskedOne(ctx context.Context, person, messageID uuid.UUID) (workflows.Asked, error) {
	row, err := s.q(ctx).AskedOne(ctx, gen.AskedOneParams{PersonID: person, MessageID: messageID})
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Asked{}, workflows.ErrNotFound
	}
	return asked(row), err
}

func asked(r gen.AskedOneRow) workflows.Asked {
	return workflows.Asked{
		MessageID: r.MessageID, RunID: r.RunID, ChannelID: r.ChannelID, ThreadRootID: orZero(r.ThreadRootID), AccountID: r.AccountID,
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt,
	}
}
