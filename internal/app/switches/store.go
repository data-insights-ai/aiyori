// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package switches

import (
	"context"
	"fmt"
	"time"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
)

// row is a switch an admin set: a switch without one is on.
type row struct {
	on        bool
	changedAt time.Time
}

// stored reads every switch an admin set, by name.
func stored(ctx context.Context, pool *pgxbackend.Pool) (map[string]row, error) {
	rows, err := pool.Querier(ctx).Query(ctx, `SELECT name, is_on, changed_at FROM switches.switches`)
	if err != nil {
		return nil, fmt.Errorf("read the switches: %w", err)
	}
	defer rows.Close()
	out := map[string]row{}
	for rows.Next() {
		var name string
		var r row
		if err := rows.Scan(&name, &r.on, &r.changedAt); err != nil {
			return nil, fmt.Errorf("read the switches: %w", err)
		}
		out[name] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the switches: %w", err)
	}
	return out, nil
}

// put sets a switch in the caller's transaction and notifies
// changedChannel there, so every process reads the switches again once it
// commits, and none for a change that rolls back.
func put(ctx context.Context, pool *pgxbackend.Pool, name string, on bool, at time.Time) error {
	q := pool.Querier(ctx)
	if _, err := q.Exec(ctx, `INSERT INTO switches.switches (name, is_on, changed_at) VALUES ($1, $2, $3)
		ON CONFLICT (name) DO UPDATE SET is_on = EXCLUDED.is_on, changed_at = EXCLUDED.changed_at`, name, on, at); err != nil {
		return fmt.Errorf("store the switch: %w", err)
	}
	return Notify(ctx, q)
}

// Notify tells every process, once the caller's transaction commits,
// to read the switches again: a change, or a demo reset that emptied
// them.
func Notify(ctx context.Context, q pgxbackend.Querier) error {
	if _, err := q.Exec(ctx, `SELECT pg_notify($1, '')`, changedChannel); err != nil {
		return fmt.Errorf("tell the processes of the switches: %w", err)
	}
	return nil
}

// Pauses are the queues the switches paused (switches.paused_queues),
// which only they resume (Queues).
type Pauses interface {
	Paused(ctx context.Context) (map[string]bool, error)
	Record(ctx context.Context, queue, owner string) error
	Forget(ctx context.Context, queue string) error
}

// QueuePauses are the queues the switches paused, on pool
// (switches.paused_queues).
func QueuePauses(pool *pgxbackend.Pool) Pauses { return queuePauses{pool} }

type queuePauses struct{ pool *pgxbackend.Pool }

func (p queuePauses) Paused(ctx context.Context) (map[string]bool, error) {
	rows, err := p.pool.Querier(ctx).Query(ctx, `SELECT queue FROM switches.paused_queues`)
	if err != nil {
		return nil, fmt.Errorf("read the paused queues: %w", err)
	}
	queues, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read the paused queues: %w", err)
	}
	out := make(map[string]bool, len(queues))
	for _, q := range queues {
		out[q] = true
	}
	return out, nil
}

func (p queuePauses) Record(ctx context.Context, queue, owner string) error {
	if _, err := p.pool.Querier(ctx).Exec(ctx, `INSERT INTO switches.paused_queues (queue, module) VALUES ($1, $2)
		ON CONFLICT (queue) DO NOTHING`, queue, owner); err != nil {
		return fmt.Errorf("record the paused queue: %w", err)
	}
	return nil
}

func (p queuePauses) Forget(ctx context.Context, queue string) error {
	if _, err := p.pool.Querier(ctx).Exec(ctx, `DELETE FROM switches.paused_queues WHERE queue = $1`, queue); err != nil {
		return fmt.Errorf("forget the paused queue: %w", err)
	}
	return nil
}
