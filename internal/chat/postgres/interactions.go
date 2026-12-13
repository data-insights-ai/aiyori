// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// InsertInteraction implements chat.Store.
func (s *Store) InsertInteraction(ctx context.Context, i chat.Interaction) error {
	ui, err := json.Marshal(i.UI)
	if err != nil {
		return err
	}
	asked, forID, key := wakeOf(i.Wake)
	return schema.Err(s.q(ctx).InsertInteraction(ctx, gen.InsertInteractionParams{
		MessageID: i.MessageID, Ui: ui, People: schema.NonNil(i.People), PerPerson: i.PerPerson,
		ClosedAt: i.ClosedAt, UpdatedAt: i.UpdatedAt, WakeAsked: asked, WakeFor: forID, WakeKeyID: key,
	}))
}

// InteractionForUpdate implements chat.Store.
func (s *Store) InteractionForUpdate(ctx context.Context, messageID uuid.UUID) (chat.Interaction, error) {
	row, err := s.q(ctx).InteractionForUpdate(ctx, messageID)
	if err != nil {
		return chat.Interaction{}, schema.Err(err)
	}
	return toInteraction(row)
}

// UpdateInteraction implements chat.Store.
func (s *Store) UpdateInteraction(ctx context.Context, i chat.Interaction) error {
	ui, err := json.Marshal(i.UI)
	if err != nil {
		return err
	}
	asked, forID, key := wakeOf(i.Wake)
	return s.q(ctx).UpdateInteraction(ctx, gen.UpdateInteractionParams{
		MessageID: i.MessageID, Ui: ui, People: schema.NonNil(i.People), ClosedAt: i.ClosedAt,
		UpdatedAt: i.UpdatedAt, WakeAsked: asked, WakeFor: forID, WakeKeyID: key,
	})
}

// InteractionsOf implements chat.Store.
func (s *Store) InteractionsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]chat.Interaction, error) {
	rows, err := s.q(ctx).InteractionsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]chat.Interaction, len(rows))
	for _, r := range rows {
		i, err := toInteraction(r)
		if err != nil {
			return nil, err
		}
		out[i.MessageID] = i
	}
	return out, nil
}

// InsertInteractionAnswer implements chat.Store.
func (s *Store) InsertInteractionAnswer(ctx context.Context, a chat.InteractionAnswer) (bool, error) {
	values, err := json.Marshal(valuesOrEmpty(a.Values))
	if err != nil {
		return false, err
	}
	n, err := s.q(ctx).InsertInteractionAnswer(ctx, gen.InsertInteractionAnswerParams{
		MessageID: a.MessageID, UserID: a.UserID, Action: a.Action, Values: values, AnsweredAt: a.AnsweredAt,
	})
	return n > 0, err
}

// AnswerSummaries implements chat.Store: three reads for a page, however
// many messages it holds.
func (s *Store) AnswerSummaries(ctx context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]chat.AnswerSummary, error) {
	counts, err := s.q(ctx).AnswerCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]chat.AnswerSummary, len(counts))
	for _, c := range counts {
		out[c.MessageID] = chat.AnswerSummary{Count: int(c.Answers)}
	}
	if len(counts) == 0 {
		return out, nil
	}
	last, err := s.q(ctx).LastAnswers(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range last {
		sum := out[r.MessageID]
		sum.Last = &chat.InteractionAnswer{MessageID: r.MessageID, UserID: r.UserID, Action: r.Action, AnsweredAt: r.AnsweredAt}
		out[r.MessageID] = sum
	}
	mine, err := s.q(ctx).AnswersOfUser(ctx, gen.AnswersOfUserParams{Ids: ids, UserID: caller})
	if err != nil {
		return nil, err
	}
	for _, r := range mine {
		a, err := schema.InteractionAnswer(r)
		if err != nil {
			return nil, err
		}
		sum := out[r.MessageID]
		sum.Mine = &a
		out[r.MessageID] = sum
	}
	return out, nil
}

// InteractionAnswerOf implements chat.Store.
func (s *Store) InteractionAnswerOf(ctx context.Context, messageID, userID uuid.UUID) (chat.InteractionAnswer, error) {
	row, err := s.q(ctx).InteractionAnswerOf(ctx, gen.InteractionAnswerOfParams{MessageID: messageID, UserID: userID})
	if err != nil {
		return chat.InteractionAnswer{}, schema.Err(err)
	}
	return schema.InteractionAnswer(row)
}

// InteractionAnswers implements chat.Store.
func (s *Store) InteractionAnswers(ctx context.Context, messageID, after uuid.UUID, limit int) ([]chat.InteractionAnswer, error) {
	rows, err := s.q(ctx).InteractionAnswers(ctx, gen.InteractionAnswersParams{MessageID: messageID, UserID: after, Limit: safecast.IntToInt32(min(limit, 1000))})
	if err != nil {
		return nil, err
	}
	return schema.InteractionAnswers(rows)
}

// DeleteInteraction implements chat.Store.
func (s *Store) DeleteInteraction(ctx context.Context, messageID uuid.UUID) error {
	if err := s.q(ctx).DeleteInteractionAnswers(ctx, messageID); err != nil {
		return err
	}
	return s.q(ctx).DeleteInteraction(ctx, messageID)
}

func toInteraction(r gen.ChatInteraction) (chat.Interaction, error) {
	i := chat.Interaction{MessageID: r.MessageID, People: r.People, PerPerson: r.PerPerson, ClosedAt: r.ClosedAt, UpdatedAt: r.UpdatedAt}
	if err := json.Unmarshal(r.Ui, &i.UI); err != nil {
		return chat.Interaction{}, fmt.Errorf("interaction of %s: %w", r.MessageID, err)
	}
	if r.WakeAsked != nil && r.WakeFor != nil {
		i.Wake = &chat.InteractionWake{Asked: chat.Asking(*r.WakeAsked), For: *r.WakeFor, KeyID: maybe.Value(r.WakeKeyID)}
	}
	return i, nil
}

func wakeOf(w *chat.InteractionWake) (*string, *uuid.UUID, *uuid.UUID) {
	if w == nil {
		return nil, nil, nil
	}
	asked := string(w.Asked)
	return &asked, &w.For, nullable(w.KeyID)
}

func valuesOrEmpty(v map[string]rich.FieldValue) map[string]rich.FieldValue {
	if v == nil {
		return map[string]rich.FieldValue{}
	}
	return v
}
