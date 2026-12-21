// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
)

// Copies is module.Copies on the schema assistant: the event rules and
// recurring tasks the upgrade to 0.5.0 copies into workflows (ADR 0037).
type Copies struct {
	db  *pgxbackend.Pool
	now func() time.Time
}

// NewCopies returns the store on db, marking copies at now's time.
func NewCopies(db *pgxbackend.Pool, now func() time.Time) *Copies {
	return &Copies{db: db, now: now}
}

func (c *Copies) q(ctx context.Context) *gen.Queries { return gen.New(c.db.Querier(ctx)) }

// UncopiedRules implements module.Copies.
func (c *Copies) UncopiedRules(ctx context.Context, after uuid.UUID, limit int) ([]module.CopiedRule, error) {
	rows, err := c.q(ctx).UncopiedEventRules(ctx, gen.UncopiedEventRulesParams{After: after, Lim: safecast.IntToInt32(limit)})
	out := make([]module.CopiedRule, len(rows))
	for i, r := range rows {
		out[i] = module.CopiedRule{
			ID: r.ID, ChannelID: r.ChannelID, AgentID: r.AssistantID, CreatedBy: maybe.Value(r.CreatedBy), SenderID: maybe.Value(r.SenderID),
			Name: r.Name, Kind: r.Kind, Pattern: r.Pattern, Instruction: r.Instruction, Words: r.Words,
			AfterMinutes: int(r.AfterMinutes), Paused: r.Paused,
		}
	}
	return out, err
}

// UncopiedTasks implements module.Copies.
func (c *Copies) UncopiedTasks(ctx context.Context, after uuid.UUID, limit int) ([]module.CopiedTask, error) {
	rows, err := c.q(ctx).UncopiedRecurringTasks(ctx, gen.UncopiedRecurringTasksParams{After: after, Lim: safecast.IntToInt32(limit)})
	out := make([]module.CopiedTask, len(rows))
	for i, r := range rows {
		out[i] = module.CopiedTask{
			ID: r.ID, AgentID: r.AssistantID, UserID: r.UserID, Instruction: r.Instruction, Repeat: maybe.Value(r.Repeat),
			TimeZone: r.TimeZone, RunAt: maybe.Value(r.RunAt),
			Bounded: r.KeyID != nil || r.ChannelID != nil || !r.PersonSet && maybe.Value(r.ConfirmedBy) != r.UserID,
		}
	}
	return out, err
}

// MarkCopied implements module.Copies: the id is a rule's or a task's.
func (c *Copies) MarkCopied(ctx context.Context, id uuid.UUID) error {
	at := c.now()
	return c.db.InTx(ctx, func(ctx context.Context) error {
		if err := c.q(ctx).MarkEventRuleCopied(ctx, gen.MarkEventRuleCopiedParams{ID: id, CopiedAt: &at}); err != nil {
			return err
		}
		return c.q(ctx).MarkTaskCopied(ctx, gen.MarkTaskCopiedParams{ID: id, CopiedAt: &at})
	})
}

// ActiveCopies implements module.Copies.
func (c *Copies) ActiveCopies(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return c.q(ctx).ActiveCopies(ctx, gen.ActiveCopiesParams{After: after, Lim: safecast.IntToInt32(limit)})
}

// RetireCopy implements module.Copies: a stopped rule pauses, as a person
// who paused it; a task has no pause and goes.
func (c *Copies) RetireCopy(ctx context.Context, id uuid.UUID, deleted bool) error {
	return c.db.InTx(ctx, func(ctx context.Context) error {
		q := c.q(ctx)
		err := q.PauseCopiedRule(ctx, gen.PauseCopiedRuleParams{ID: id, At: c.now()})
		if deleted {
			err = q.DeleteCopiedRule(ctx, id)
		}
		if err != nil {
			return err
		}
		return q.DeleteCopiedTask(ctx, id)
	})
}
