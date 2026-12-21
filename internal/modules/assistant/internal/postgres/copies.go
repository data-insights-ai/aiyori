// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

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
			AfterMinutes: int(r.AfterMinutes), Paused: r.Paused, Read: ruleRead(gen.AssistantEventRule(r)),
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
			Read:    taskRead(gen.AssistantTask(r)),
		}
	}
	return out, err
}

// MarkCopied implements module.Copies: the id is a rule's or a task's,
// marked only while it is as the copy read it (read).
func (c *Copies) MarkCopied(ctx context.Context, id uuid.UUID, read string) (bool, error) {
	at := c.now()
	marked := false
	err := c.db.InTx(ctx, func(ctx context.Context) error {
		q := c.q(ctx)
		r, err := q.UncopiedRuleForCopy(ctx, id)
		if err == nil {
			if marked = ruleRead(r) == read; !marked {
				return nil
			}
			return q.MarkEventRuleCopied(ctx, gen.MarkEventRuleCopiedParams{ID: id, CopiedAt: &at})
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		t, err := q.UncopiedTaskForCopy(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			there, err := q.CopySourceExists(ctx, gen.CopySourceExistsParams{ID: id, WithTasks: true})
			if err == nil && !there.Bool {
				err = module.ErrCopySourceGone
			}
			return err
		}
		if err != nil {
			return err
		}
		if marked = taskRead(t) == read; !marked {
			return nil
		}
		return q.MarkTaskCopied(ctx, gen.MarkTaskCopiedParams{ID: id, CopiedAt: &at})
	})
	return marked, err
}

// ruleRead is what of a rule its copy depends on: a person's edit
// writes updated_at.
func ruleRead(r gen.AssistantEventRule) string { return r.UpdatedAt.UTC().Format(time.RFC3339Nano) }

// taskRead is what of a recurring task its copy depends on: its
// instruction, repeat and time of day (and weekday, weekly), and what
// bounds it; not its next run, which moves as it runs.
func taskRead(t gen.AssistantTask) string {
	at, layout := maybe.Value(t.RunAt), "15:04"
	if maybe.Value(t.Repeat) == "weekly" {
		layout = "Mon 15:04"
	}
	if loc, err := time.LoadLocation(t.TimeZone); err == nil {
		at = at.In(loc)
	}
	return fmt.Sprintf("%q %q %q %s %v %v %t %v", t.Instruction, maybe.Value(t.Repeat), t.TimeZone, at.Format(layout),
		maybe.Value(t.KeyID), maybe.Value(t.ChannelID), t.PersonSet, maybe.Value(t.ConfirmedBy))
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

// ResumeCopy implements module.Copies: the rule of a copy enabled again
// runs again; a task, deleted when it stopped, stays gone.
func (c *Copies) ResumeCopy(ctx context.Context, id uuid.UUID) error {
	return c.q(ctx).ResumeCopiedRule(ctx, gen.ResumeCopiedRuleParams{ID: id, At: c.now()})
}

// CopySourceThere implements module.Copies.
func (c *Copies) CopySourceThere(ctx context.Context, id uuid.UUID, withTasks bool) (bool, error) {
	there, err := c.q(ctx).CopySourceExists(ctx, gen.CopySourceExistsParams{ID: id, WithTasks: withTasks})
	return there.Bool, err
}
