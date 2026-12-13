// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Hooks implements hooks.Store and assistant.Confirmations: the hooks and
// the confirmations of the schema. A change of a confirmation tells its
// person through the outbox in its transaction; deciding one enqueues
// its answer's job there too.
type Hooks struct {
	db     *pgxbackend.Pool
	events *outbox.Writer
	queue  ResumeQueue
}

// ResumeQueue enqueues the job of an answer again once its confirmation
// is decided; internal/modules/assistant/internal/answering/jobs implements it.
type ResumeQueue interface {
	ResumeTx(ctx context.Context, tx pgx.Tx, j chat.AnswerJob, confirmationID uuid.UUID) error
}

// NewHooks returns the store on db, writing events through events and
// enqueuing on queue; the work role, which decides nothing, has none.
func NewHooks(db *pgxbackend.Pool, events *outbox.Writer, queue ResumeQueue) *Hooks {
	return &Hooks{db: db, events: events, queue: queue}
}

// Hooks implements hooks.Store.
func (h *Hooks) Hooks(ctx context.Context, scope hooks.Scope, owner uuid.UUID) ([]hooks.Hook, error) {
	rows, err := h.q(ctx).Hooks(ctx, gen.HooksParams{Scope: string(scope), OwnerID: owner})
	return toHooks(rows), err
}

// Owners implements hooks.Store.
func (h *Hooks) Owners(ctx context.Context, scope hooks.Scope) ([]hooks.Owner, error) {
	rows, err := h.q(ctx).HookOwners(ctx, string(scope))
	out := make([]hooks.Owner, len(rows))
	for i, r := range rows {
		out[i] = hooks.Owner{ID: r.OwnerID, Hooks: int(r.Hooks)}
	}
	return out, err
}

// Bound implements hooks.Store.
func (h *Hooks) Bound(ctx context.Context, s runs.RunScope) ([]hooks.Hook, error) {
	rows, err := h.q(ctx).BoundHooks(ctx, gen.BoundHooksParams{AssistantID: s.AssistantID, ChannelID: s.ChannelID, PersonID: s.PersonID, AskerID: s.AskerID})
	return toHooks(rows), err
}

// Hook implements hooks.Store.
func (h *Hooks) Hook(ctx context.Context, id uuid.UUID) (hooks.Hook, error) {
	row, err := h.q(ctx).Hook(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return hooks.Hook{}, assistant.ErrNotFound
	}
	return toHook(row), err
}

// InsertHook implements hooks.Store.
func (h *Hooks) InsertHook(ctx context.Context, in hooks.Hook, ch assistant.Event) error {
	err := h.inTx(ctx, ch, func(q *gen.Queries) error {
		return q.InsertHook(ctx, insertHook(in))
	})
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return fmt.Errorf("%w: name: the scope has a hook of this name", assistant.ErrConflict)
	}
	return err
}

// DeleteHook implements hooks.Store.
func (h *Hooks) DeleteHook(ctx context.Context, id uuid.UUID, ch assistant.Event) error {
	return h.inTx(ctx, ch, func(q *gen.Queries) error {
		return found(q.DeleteHook(ctx, id))
	})
}

// inTx runs fn in a transaction that also writes ch, once per topic,
// as the other stores' changes do.
func (h *Hooks) inTx(ctx context.Context, ch assistant.Event, fn func(*gen.Queries) error) error {
	return changes{db: h.db, events: h.events}.inTx(ctx, ch, fn)
}

// PendingConfirmations implements hooks.Store.
func (h *Hooks) PendingConfirmations(ctx context.Context, personID uuid.UUID, t time.Time) ([]runs.Confirmation, error) {
	rows, err := h.q(ctx).PendingConfirmations(ctx, gen.PendingConfirmationsParams{RequestedBy: personID, At: t})
	if err != nil {
		return nil, err
	}
	return toConfirmations(rows)
}

// Confirmation implements hooks.Store.
func (h *Hooks) Confirmation(ctx context.Context, id uuid.UUID) (runs.Confirmation, error) {
	row, err := h.q(ctx).Confirmation(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return runs.Confirmation{}, assistant.ErrNotFound
	}
	if err != nil {
		return runs.Confirmation{}, err
	}
	return toConfirmation(row)
}

func toHooks(rows []gen.AssistantHook) []hooks.Hook {
	out := make([]hooks.Hook, len(rows))
	for i, r := range rows {
		out[i] = toHook(r)
	}
	return out
}

// toHook is a stored hook.
func toHook(r gen.AssistantHook) hooks.Hook {
	return hooks.Hook{
		ID: r.ID, Scope: hooks.Scope(r.Scope), OwnerID: r.OwnerID, Name: r.Name, Action: hooks.Action(r.Action),
		Tools: r.Tools, Targets: r.Targets, Pattern: r.Pattern, MaxChars: int(r.MaxChars), Priority: int(r.Priority),
		Mode: hooks.Mode(r.Mode), CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
		Trust: hooks.Trust{
			Level: runs.Level(value0(r.Level)), ChannelID: maybe.Value(r.ChannelID), Unattended: r.Unattended, Guards: r.Guards,
			CallsPerHour: int(r.CallsPerHour), ExternalPerHour: int(r.ExternalPerHour), ExpiresAt: r.ExpiresAt,
		},
	}
}

func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func insertHook(in hooks.Hook) gen.InsertHookParams {
	var level *string
	if in.Trust.Level != "" {
		level = new(string(in.Trust.Level))
	}
	return gen.InsertHookParams{
		ID: in.ID, Scope: string(in.Scope), OwnerID: in.OwnerID, Name: in.Name, Action: string(in.Action),
		Tools: orEmpty(in.Tools), Targets: orEmpty(in.Targets), Pattern: in.Pattern, MaxChars: count(in.MaxChars),
		Priority: safecast.IntToInt32(in.Priority), Mode: string(in.Mode), CreatedBy: in.CreatedBy, CreatedAt: in.CreatedAt,
		Level: level, ChannelID: nullable(in.Trust.ChannelID), Unattended: in.Trust.Unattended, Guards: orEmpty(in.Trust.Guards),
		CallsPerHour: safecast.IntToInt32(in.Trust.CallsPerHour), ExternalPerHour: safecast.IntToInt32(in.Trust.ExternalPerHour), ExpiresAt: in.Trust.ExpiresAt,
	}
}

// ReplaceHook implements hooks.Store.
func (h *Hooks) ReplaceHook(ctx context.Context, in hooks.Hook, ch assistant.Event) error {
	return h.inTx(ctx, ch, func(q *gen.Queries) error {
		if err := q.DeleteNamedHook(ctx, gen.DeleteNamedHookParams{Scope: string(in.Scope), OwnerID: in.OwnerID, Name: in.Name}); err != nil {
			return err
		}
		return q.InsertHook(ctx, insertHook(in))
	})
}

// Policy implements hooks.Store: the defaults without a row.
func (h *Hooks) Policy(ctx context.Context) (hooks.Policy, error) {
	r, err := h.q(ctx).TrustPolicy(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return hooks.DefaultPolicy(), nil
	}
	if err != nil {
		return hooks.Policy{}, err
	}
	var levels map[string]runs.Level
	if err := json.Unmarshal(r.MaxLevels, &levels); err != nil {
		return hooks.Policy{}, fmt.Errorf("trust policy: %w", err)
	}
	return hooks.Policy{
		MaxLevels: levels, Blanket: r.Blanket, InternalMailOnly: r.InternalMailOnly, InternalDomains: r.InternalDomains,
		RuleDays: int(r.RuleDays), CallsPerHour: int(r.CallsPerHour), ExternalPerHour: int(r.ExternalPerHour), Unattended: r.Unattended,
		UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt,
	}, nil
}

// SetPolicy implements hooks.Store.
func (h *Hooks) SetPolicy(ctx context.Context, p hooks.Policy, ch assistant.Event) error {
	levels, err := json.Marshal(p.MaxLevels)
	if err != nil {
		return err
	}
	if p.MaxLevels == nil {
		levels = []byte("{}")
	}
	return h.inTx(ctx, ch, func(q *gen.Queries) error {
		return q.SetTrustPolicy(ctx, gen.SetTrustPolicyParams{
			MaxLevels: levels, Blanket: p.Blanket, InternalMailOnly: p.InternalMailOnly, InternalDomains: orEmpty(p.InternalDomains),
			RuleDays: safecast.IntToInt32(p.RuleDays), CallsPerHour: safecast.IntToInt32(p.CallsPerHour), ExternalPerHour: safecast.IntToInt32(p.ExternalPerHour),
			Unattended: p.Unattended, UpdatedBy: p.UpdatedBy, UpdatedAt: p.UpdatedAt,
		})
	})
}

// UseWithin implements runs.TrustUses: under the rule's advisory lock it
// counts the hour before at and records the call only within caps.
func (h *Hooks) UseWithin(ctx context.Context, rule uuid.UUID, at time.Time, external int, caps runs.Caps) (ok bool, used runs.Caps, err error) {
	err = h.db.InTx(ctx, func(ctx context.Context) error {
		q := h.q(ctx)
		if err := q.LockTrustUses(ctx, rule); err != nil {
			return err
		}
		r, err := q.TrustUsed(ctx, gen.TrustUsedParams{HookID: rule, Since: at.Add(-time.Hour)})
		if err != nil {
			return err
		}
		used = runs.Caps{Calls: int(r.Calls), External: int(r.External)}
		if used.Calls >= caps.Calls || used.External+external > caps.External {
			return nil
		}
		ok = true
		return q.UseTrust(ctx, gen.UseTrustParams{HookID: rule, UsedAt: at, External: safecast.IntToInt32(external)})
	})
	return ok && err == nil, used, err
}

// Within implements runs.TrustUses: the count of the hour before at,
// read without the rule's lock and recording nothing.
func (h *Hooks) Within(ctx context.Context, rule uuid.UUID, at time.Time, external int, caps runs.Caps) (bool, runs.Caps, error) {
	r, err := h.q(ctx).TrustUsed(ctx, gen.TrustUsedParams{HookID: rule, Since: at.Add(-time.Hour)})
	if err != nil {
		return false, runs.Caps{}, err
	}
	used := runs.Caps{Calls: int(r.Calls), External: int(r.External)}
	return used.Calls < caps.Calls && used.External+external <= caps.External, used, nil
}
