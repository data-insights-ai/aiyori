// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
)

// EventRules is rules.Store on the schema assistant; its changes go
// into the outbox with WithOutbox.
type EventRules struct {
	changes changes
}

// NewEventRules returns the store on db.
func NewEventRules(db *pgxbackend.Pool, opts ...Option,
) *EventRules {
	return &EventRules{changes: newChanges(db, opts)}
}

// RulesOf implements rules.Store.
func (s *EventRules) RulesOf(ctx context.Context, channelID uuid.UUID) ([]rules.Rule, error) {
	rows, err := s.q(ctx).EventRulesOfChannel(ctx, channelID)
	return toEventRules(rows), err
}

// Rule implements rules.Store.
func (s *EventRules) Rule(ctx context.Context, id uuid.UUID) (rules.Rule, error) {
	row, err := s.q(ctx).EventRule(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return rules.Rule{}, assistant.ErrNotFound
	}
	return toEventRule(row), err
}

// InsertRule implements rules.Store: it counts the channel's rules
// and adds r under the channel's lock, so two at once cannot pass limit.
func (s *EventRules) InsertRule(ctx context.Context, r rules.Rule, limit int, ev assistant.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		if err := q.LockEventRules(ctx, "rules:"+r.ChannelID.String()); err != nil {
			return err
		}
		n, err := q.CountEventRules(ctx, r.ChannelID)
		if err != nil {
			return err
		}
		if n >= int64(limit) {
			return fmt.Errorf("%w: a channel holds at most %d event rules", assistant.ErrConflict, limit)
		}
		return ruleNameTaken(q.InsertEventRule(ctx, gen.InsertEventRuleParams{
			ID: r.ID, ChannelID: r.ChannelID, AssistantID: r.AssistantID, Name: r.Name, Kind: string(r.Kind), Words: orNone(r.Words),
			Pattern: r.Pattern, SenderID: nullable(r.SenderID), Instruction: r.Instruction, AfterMinutes: minutes(r.AfterMinutes),
			Paused: r.Paused, CreatedBy: nullable(r.CreatedBy), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}))
	})
}

// UpdateRule implements rules.Store.
func (s *EventRules) UpdateRule(ctx context.Context, r rules.Rule, readAt time.Time, ev assistant.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		n, err := q.UpdateEventRule(ctx, gen.UpdateEventRuleParams{
			ID: r.ID, Name: r.Name, Words: orNone(r.Words), Pattern: r.Pattern, Instruction: r.Instruction,
			AfterMinutes: minutes(r.AfterMinutes), Paused: r.Paused, UpdatedAt: r.UpdatedAt, ReadAt: readAt,
		})
		if err != nil {
			return ruleNameTaken(err)
		}
		if n == 0 {
			return unchanged(ctx, q, r.ID, fmt.Errorf("%w: version: the rule changed meanwhile; read it again", assistant.ErrConflict))
		}
		return nil
	})
}

// DeleteRule implements rules.Store.
func (s *EventRules) DeleteRule(ctx context.Context, id uuid.UUID, ev assistant.Event) error {
	return s.changes.inTx(ctx, ev, func(q *gen.Queries) error {
		n, err := q.DeleteEventRule(ctx, id)
		if err == nil && n == 0 {
			return unchanged(ctx, q, id, assistant.ErrNotFound)
		}
		return err
	})
}

// unchanged is why a write to the rule of id changed nothing: the upgrade
// copied it since it was read, or else other.
func unchanged(ctx context.Context, q *gen.Queries, id uuid.UUID, other error) error {
	row, err := q.EventRule(ctx, id)
	switch {
	case err == nil && row.CopiedAt != nil:
		return rules.ErrCopied
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	return other
}

// ActiveRules implements rules.Store.
func (s *EventRules) ActiveRules(ctx context.Context, channelID uuid.UUID, kinds []rules.Kind) ([]rules.Rule, error) {
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = string(k)
	}
	rows, err := s.q(ctx).ActiveEventRules(ctx, gen.ActiveEventRulesParams{ChannelID: channelID, Kinds: names})
	return toEventRules(rows), err
}

// FollowUpRules implements rules.Store.
func (s *EventRules) FollowUpRules(ctx context.Context, after uuid.UUID, limit int) ([]rules.Rule, error) {
	rows, err := s.q(ctx).FollowUpRules(ctx, gen.FollowUpRulesParams{After: after, Lim: safecast.IntToInt32(max(limit, 1))})
	return toEventRules(rows), err
}

// TakeRun implements rules.Store: it counts the answers the
// channel's rules opened since and adds one at, under the channel's lock.
func (s *EventRules) TakeRun(ctx context.Context, channelID uuid.UUID, at, since time.Time, limit int) (bool, error) {
	taken := false
	err := s.changes.inTxAll(ctx, nil, func(q *gen.Queries) error {
		if err := q.LockEventRules(ctx, "runs:"+channelID.String()); err != nil {
			return err
		}
		n, err := q.EventRuleRunsSince(ctx, gen.EventRuleRunsSinceParams{ChannelID: channelID, Since: since})
		if err != nil || n >= int64(limit) {
			return err
		}
		taken = true
		return q.InsertEventRuleRun(ctx, gen.InsertEventRuleRunParams{ID: uuid.NewV7(), ChannelID: channelID, OpenedAt: at})
	})
	return taken && err == nil, err
}

// PruneRuns implements rules.Store.
func (s *EventRules) PruneRuns(ctx context.Context, before time.Time) error {
	return s.q(ctx).PruneEventRuleRuns(ctx, before)
}

// Fire implements rules.Store.
func (s *EventRules) Fire(ctx context.Context, ruleID, subjectID uuid.UUID, at time.Time) (bool, error) {
	n, err := s.q(ctx).InsertEventRuleFiring(ctx, gen.InsertEventRuleFiringParams{RuleID: ruleID, SubjectID: subjectID, FiredAt: at})
	return n > 0, err
}

// Unfire implements rules.Store.
func (s *EventRules) Unfire(ctx context.Context, ruleID, subjectID uuid.UUID) error {
	return s.q(ctx).DeleteEventRuleFiring(ctx, gen.DeleteEventRuleFiringParams{RuleID: ruleID, SubjectID: subjectID})
}

// RulesOfPerson implements rules.Store.
func (s *EventRules) RulesOfPerson(ctx context.Context, userID uuid.UUID) ([]rules.Rule, error) {
	rows, err := s.q(ctx).EventRulesOfPerson(ctx, &userID)
	return toEventRules(rows), err
}

// ErasePerson implements rules.Store, in one transaction.
func (s *EventRules) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	return s.changes.inTxAll(ctx, nil, func(q *gen.Queries) error {
		if _, err := q.EraseEventRulesSender(ctx, &userID); err != nil {
			return err
		}
		if err := q.EraseEventRulesCreator(ctx, &userID); err != nil {
			return err
		}
		return q.EraseEventRuleFirings(ctx, userID)
	})
}

// VisitorRules implements rules.Store.
func (s *EventRules) VisitorRules(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) ([]rules.Rule, error) {
	rows, err := s.q(ctx).VisitorEventRules(ctx, gen.VisitorEventRulesParams{UserID: userID, Channels: orNoIDs(channels)})
	return toEventRules(rows), err
}

// DeleteRules implements rules.Store, in one transaction with evs.
func (s *EventRules) DeleteRules(ctx context.Context, ids []uuid.UUID, evs []assistant.Event) error {
	return s.changes.inTxAll(ctx, evs, func(q *gen.Queries) error {
		return q.DeleteEventRules(ctx, ids)
	})
}

func orNoIDs(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

func ruleNameTaken(err error) error {
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return fmt.Errorf("%w: name: the channel has an event rule of this name", assistant.ErrConflict)
	}
	return err
}

// minutes stores a follow-up's delay, which the rules bound far below
// the column's range.
func minutes(n int) int32 { return safecast.IntToInt32(max(n, 0)) }

func orNone(words []string) []string {
	if words == nil {
		return []string{}
	}
	return words
}

func toEventRules(rows []gen.AssistantEventRule) []rules.Rule {
	out := make([]rules.Rule, len(rows))
	for i, r := range rows {
		out[i] = toEventRule(r)
	}
	return out
}

func toEventRule(r gen.AssistantEventRule) rules.Rule {
	return rules.Rule{
		ID: r.ID, ChannelID: r.ChannelID, AssistantID: r.AssistantID, Name: r.Name, Kind: rules.Kind(r.Kind), Words: r.Words,
		Pattern: r.Pattern, SenderID: maybe.Value(r.SenderID), Instruction: r.Instruction, AfterMinutes: int(r.AfterMinutes),
		Paused: r.Paused, CreatedBy: maybe.Value(r.CreatedBy), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Copied: r.CopiedAt != nil,
	}
}
