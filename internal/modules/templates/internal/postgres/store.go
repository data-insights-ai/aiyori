// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the templates module's applied and written
// templates and its policy in its
// PostgreSQL schema "templates", through the queries sqlc generates into
// gen. Applying writes its event into rho-kit's outbox in the
// transaction of the row.
package postgres

import (
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt
var rightsFiles embed.FS

// Rights holds what the api's login may do in the schema
// (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("templates/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements applying.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

var _ applying.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Insert implements applying.Store: the row and its event commit together.
func (s *Store) Insert(ctx context.Context, a applying.Applied, ev templates.AppliedEvent) error {
	values, err := json.Marshal(a.Values, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode the values: %w", err)
	}
	parts, err := json.Marshal(storedParts(a.Parts))
	if err != nil {
		return fmt.Errorf("encode the parts: %w", err)
	}
	payload, err := ev.Payload()
	if err != nil {
		return fmt.Errorf("encode the event: %w", err)
	}
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		err := s.q(ctx).InsertApplied(ctx, gen.InsertAppliedParams{
			ID: a.ID, TemplateID: a.TemplateID, Source: string(a.Source), Version: safecast.IntToInt32(a.Version), ParameterValues: values,
			AppliedBy: optional(a.AppliedBy), OwnerID: optional(a.OwnerID), AppliedAt: a.AppliedAt, Parts: parts,
		})
		if err != nil {
			return err
		}
		return s.writeEvent(ctx, ev, payload)
	})
}

// AddInvitations implements applying.Store: the row is locked while its
// parts are read and written, so two calls at once keep each other's ids.
func (s *Store) AddInvitations(ctx context.Context, id uuid.UUID, issued map[uuid.UUID][]uuid.UUID, ev templates.AppliedEvent) error {
	payload, err := ev.Payload()
	if err != nil {
		return fmt.Errorf("encode the event: %w", err)
	}
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		raw, err := s.q(ctx).AppliedPartsForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return templates.ErrNotFound
		}
		if err != nil {
			return err
		}
		var parts []applying.AppliedPart
		if err := json.Unmarshal(raw, &parts); err != nil {
			return fmt.Errorf("decode the parts of %s: %w", id, err)
		}
		if raw, err = json.Marshal(applying.WithInvitations(parts, issued)); err != nil {
			return fmt.Errorf("encode the parts: %w", err)
		}
		if err := s.q(ctx).SetAppliedParts(ctx, gen.SetAppliedPartsParams{ID: id, Parts: raw}); err != nil {
			return err
		}
		return s.writeEvent(ctx, ev, payload)
	})
}

// Replace implements applying.Store: the row is locked while what it
// holds is compared with what the update read.
func (s *Store) Replace(ctx context.Context, was, next applying.Applied, ev templates.AppliedEvent) error {
	values, err := json.Marshal(next.Values, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode the values: %w", err)
	}
	parts, err := json.Marshal(storedParts(next.Parts))
	if err != nil {
		return fmt.Errorf("encode the parts: %w", err)
	}
	payload, err := ev.Payload()
	if err != nil {
		return fmt.Errorf("encode the event: %w", err)
	}
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if err := s.unchanged(ctx, was); err != nil {
			return err
		}
		err := s.q(ctx).ReplaceApplied(ctx, gen.ReplaceAppliedParams{
			ID: was.ID, Version: safecast.IntToInt32(next.Version), ParameterValues: values, Parts: parts,
			ClaimedAt: maybe.Of(next.Claimed),
		})
		if err != nil {
			return err
		}
		return s.writeEvent(ctx, ev, payload)
	})
}

// locked is the row id, locked until the transaction of ctx ends.
func (s *Store) locked(ctx context.Context, id uuid.UUID) (applying.Applied, error) {
	r, err := s.q(ctx).AppliedForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return applying.Applied{}, templates.ErrNotFound
	}
	if err != nil {
		return applying.Applied{}, err
	}
	return fromRow(r)
}

// unchanged locks was's row and refuses one that is not was any more.
func (s *Store) unchanged(ctx context.Context, was applying.Applied) error {
	now, err := s.locked(ctx, was.ID)
	if err == nil && !applying.Unchanged(was, now) {
		err = templates.ErrStale
	}
	return err
}

// Claim implements applying.Store.
func (s *Store) Claim(ctx context.Context, was applying.Applied, at time.Time) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if err := s.unchanged(ctx, was); err != nil {
			return err
		}
		return s.q(ctx).ClaimApplied(ctx, gen.ClaimAppliedParams{ID: was.ID, ClaimedAt: &at})
	})
}

// Release implements applying.Store.
func (s *Store) Release(ctx context.Context, id uuid.UUID, at time.Time, restored []applying.AppliedPart) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		now, err := s.locked(ctx, id)
		if errors.Is(err, templates.ErrNotFound) || err == nil && !now.Claimed.Equal(at) {
			return nil
		}
		if err != nil {
			return err
		}
		parts, err := json.Marshal(storedParts(applying.WithRestored(now.Parts, restored)))
		if err != nil {
			return fmt.Errorf("encode the parts: %w", err)
		}
		return s.q(ctx).ReleaseApplied(ctx, gen.ReleaseAppliedParams{ID: id, Parts: parts})
	})
}

// Delete implements applying.Store.
func (s *Store) Delete(ctx context.Context, id uuid.UUID, claimed time.Time, ev templates.AppliedEvent) error {
	payload, err := ev.Payload()
	if err != nil {
		return fmt.Errorf("encode the event: %w", err)
	}
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		now, err := s.locked(ctx, id)
		if err != nil {
			return err
		}
		if !now.Claimed.Equal(claimed) {
			return templates.ErrStale
		}
		if err := s.q(ctx).DeleteApplied(ctx, id); err != nil {
			return err
		}
		return s.writeEvent(ctx, ev, payload)
	})
}

// writeEvent writes ev to each of its topics in the transaction of ctx.
func (s *Store) writeEvent(ctx context.Context, ev templates.AppliedEvent, payload []byte) error {
	for _, topic := range ev.Topics() {
		if err := s.events.Write(ctx, outbox.Live(topic, templates.EventAppliedChanged, payload)); err != nil {
			return fmt.Errorf("write the event: %w", err)
		}
	}
	return nil
}

// Applied implements applying.Store.
func (s *Store) Applied(ctx context.Context, id uuid.UUID) (applying.Applied, error) {
	r, err := s.q(ctx).Applied(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return applying.Applied{}, templates.ErrNotFound
	}
	if err != nil {
		return applying.Applied{}, err
	}
	return fromRow(r)
}

// Visible implements applying.Store.
func (s *Store) Visible(ctx context.Context, viewer uuid.UUID, admin bool, before uuid.UUID, limit int) ([]applying.Applied, error) {
	rows, err := s.q(ctx).VisibleApplied(ctx, gen.VisibleAppliedParams{
		Viewer: viewer, Admin: admin, Before: optional(before), MaxRows: safecast.IntToInt32(limit),
	})
	if err != nil {
		return nil, err
	}
	return fromRows(rows)
}

// OwnedBy implements applying.Store.
func (s *Store) OwnedBy(ctx context.Context, person uuid.UUID) ([]applying.Applied, error) {
	rows, err := s.q(ctx).AppliedOwnedBy(ctx, &person)
	if err != nil {
		return nil, err
	}
	return fromRows(rows)
}

// ErasePerson implements applying.Store.
func (s *Store) ErasePerson(ctx context.Context, person uuid.UUID) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if err := s.q(ctx).DeleteAppliedOwnedBy(ctx, &person); err != nil {
			return err
		}
		if err := s.q(ctx).ForgetApplier(ctx, &person); err != nil {
			return err
		}
		if err := s.forgetIn(ctx, person); err != nil {
			return err
		}
		return s.eraseAuthor(ctx, person)
	})
}

// forgetIn takes person's id out of the values of every row that names it.
func (s *Store) forgetIn(ctx context.Context, person uuid.UUID) error {
	rows, err := s.q(ctx).AppliedNaming(ctx, person.String())
	if err != nil {
		return err
	}
	for _, r := range rows {
		var values map[string]any
		if err := json.Unmarshal(r.ParameterValues, &values); err != nil {
			return fmt.Errorf("decode the values of %s: %w", r.ID, err)
		}
		raw, err := json.Marshal(applying.WithoutPerson(values, person), json.Deterministic(true))
		if err != nil {
			return fmt.Errorf("encode the values of %s: %w", r.ID, err)
		}
		if err := s.q(ctx).SetAppliedValues(ctx, gen.SetAppliedValuesParams{ID: r.ID, ParameterValues: raw}); err != nil {
			return err
		}
	}
	return nil
}

func fromRows(rows []gen.TemplatesApplied) ([]applying.Applied, error) {
	out := make([]applying.Applied, len(rows))
	for i, r := range rows {
		a, err := fromRow(r)
		if err != nil {
			return nil, err
		}
		out[i] = a
	}
	return out, nil
}

func fromRow(r gen.TemplatesApplied) (applying.Applied, error) {
	a := applying.Applied{
		ID: r.ID, TemplateID: r.TemplateID, Source: templates.Source(r.Source), Version: int(r.Version),
		AppliedBy: deref(r.AppliedBy), OwnerID: deref(r.OwnerID), AppliedAt: r.AppliedAt,
	}
	if r.ClaimedAt != nil {
		a.Claimed = *r.ClaimedAt
	}
	if err := json.Unmarshal(r.ParameterValues, &a.Values); err != nil {
		return applying.Applied{}, fmt.Errorf("decode the values of %s: %w", r.ID, err)
	}
	if err := json.Unmarshal(r.Parts, &a.Parts); err != nil {
		return applying.Applied{}, fmt.Errorf("decode the parts of %s: %w", r.ID, err)
	}
	a.Parts = readParts(a.Parts)
	return a, nil
}

func optional(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

func deref(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.UUID{}
	}
	return *id
}

// storedKind is the agent part's kind in the rows: "assistant", as the
// releases before 0.5.0 wrote and still read it (expand-only).
const storedKind = "assistant"

// storedParts are the parts as the rows keep them.
func storedParts(parts []applying.AppliedPart) []applying.AppliedPart {
	out := slices.Clone(parts)
	for i := range out {
		if out[i].Kind == definition.KindAgent {
			out[i].Kind = storedKind
		}
	}
	return out
}

// readParts are the parts of a row with the kinds of this release.
func readParts(parts []applying.AppliedPart) []applying.AppliedPart {
	for i := range parts {
		if parts[i].Kind == storedKind {
			parts[i].Kind = definition.KindAgent
		}
	}
	return parts
}
