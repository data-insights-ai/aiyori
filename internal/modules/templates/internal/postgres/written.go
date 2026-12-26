// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// The written templates and the policy (templates.definitions,
// templates.policy).

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

var _ templates.Store = (*Store)(nil)

// InsertWritten implements templates.Store.
func (s *Store) InsertWritten(ctx context.Context, w templates.Written, l templates.Limits, ev templates.ChangedEvent) error {
	texts, err := json.Marshal(w.Texts, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode the texts: %w", err)
	}
	return s.changed(ctx, ev, func(ctx context.Context) error {
		if err := s.room(ctx, w, l, true); err != nil {
			return err
		}
		return s.q(ctx).InsertWritten(ctx, gen.InsertWrittenParams{
			ID: w.ID, Scope: string(w.Scope), AuthorID: optional(w.AuthorID), Version: safecast.IntToInt32(w.Version), Texts: texts,
			Definition: w.Definition, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
		})
	})
}

// UpdateWritten implements templates.Store.
func (s *Store) UpdateWritten(
	ctx context.Context, w templates.Written, from int, published bool, l templates.Limits, ev templates.ChangedEvent,
) error {
	texts, err := json.Marshal(w.Texts, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode the texts: %w", err)
	}
	return s.changed(ctx, ev, func(ctx context.Context) error {
		if published {
			if err := s.room(ctx, w, l, false); err != nil {
				return err
			}
		}
		n, err := s.q(ctx).UpdateWritten(ctx, gen.UpdateWrittenParams{
			ID: w.ID, Scope: string(w.Scope), Version: safecast.IntToInt32(w.Version), Texts: texts, Definition: w.Definition,
			UpdatedAt: w.UpdatedAt, FromVersion: safecast.IntToInt32(from),
		})
		if err == nil && n == 0 {
			return templates.ErrVersion
		}
		return err
	})
}

// room refuses w past the limits: its author's, when it is a new one, and
// the workspace's for one of its scope.
func (s *Store) room(ctx context.Context, w templates.Written, l templates.Limits, isNew bool) error {
	if err := s.q(ctx).LockWritten(ctx); err != nil {
		return err
	}
	n, err := s.q(ctx).CountWritten(ctx, w.AuthorID)
	if err != nil {
		return err
	}
	if isNew && n.OfAuthor >= int64(l.PerPerson) || w.Scope == templates.ScopeWorkspace && n.OfWorkspace >= int64(l.Workspace) {
		return templates.ErrLimit
	}
	return nil
}

// DeleteWritten implements templates.Store.
func (s *Store) DeleteWritten(ctx context.Context, id uuid.UUID, version int, ev templates.ChangedEvent) error {
	return s.changed(ctx, ev, func(ctx context.Context) error {
		n, err := s.q(ctx).DeleteWritten(ctx, gen.DeleteWrittenParams{ID: id, Version: safecast.IntToInt32(version)})
		if err == nil && n == 0 {
			return templates.ErrVersion
		}
		return err
	})
}

// changed runs write and writes ev, in one transaction.
func (s *Store) changed(ctx context.Context, ev templates.ChangedEvent, write func(context.Context) error) error {
	payload, err := ev.Payload()
	if err != nil {
		return fmt.Errorf("encode the event: %w", err)
	}
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if err := write(ctx); err != nil {
			return err
		}
		if err := s.events.Write(ctx, outbox.Live(ev.Topic(), templates.EventChanged, payload)); err != nil {
			return fmt.Errorf("write the event: %w", err)
		}
		return nil
	})
}

// Written implements templates.Store.
func (s *Store) Written(ctx context.Context, id uuid.UUID) (templates.Written, error) {
	r, err := s.q(ctx).Written(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return templates.Written{}, templates.ErrNotFound
	}
	if err != nil {
		return templates.Written{}, err
	}
	return writtenOf(r)
}

// VisibleWritten implements templates.Store.
func (s *Store) VisibleWritten(ctx context.Context, viewer, before uuid.UUID, limit int) ([]templates.Written, error) {
	rows, err := s.q(ctx).VisibleWritten(ctx, gen.VisibleWrittenParams{Viewer: viewer, Before: optional(before), MaxRows: safecast.IntToInt32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]templates.Written, len(rows))
	for i, r := range rows {
		out[i], err = writtenOf(gen.TemplatesDefinition{
			ID: r.ID, Scope: r.Scope, AuthorID: r.AuthorID, Version: r.Version, Texts: r.Texts, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// WrittenBy implements templates.Store.
func (s *Store) WrittenBy(ctx context.Context, person uuid.UUID) ([]templates.Written, error) {
	rows, err := s.q(ctx).WrittenBy(ctx, &person)
	if err != nil {
		return nil, err
	}
	out := make([]templates.Written, len(rows))
	for i, r := range rows {
		if out[i], err = writtenOf(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func writtenOf(r gen.TemplatesDefinition) (templates.Written, error) {
	w := templates.Written{
		ID: r.ID, Scope: templates.Scope(r.Scope), AuthorID: deref(r.AuthorID), Version: int(r.Version), Definition: r.Definition,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if err := json.Unmarshal(r.Texts, &w.Texts); err != nil {
		return templates.Written{}, fmt.Errorf("decode the texts of %s: %w", r.ID, err)
	}
	return w, nil
}

// Policy implements templates.Store.
func (s *Store) Policy(ctx context.Context) (templates.Policy, error) {
	rows, err := s.q(ctx).Policy(ctx)
	if err != nil || len(rows) == 0 {
		return templates.DefaultPolicy(), err
	}
	r := rows[0]
	return templates.Policy{
		Version: int(r.Version), Apply: templates.Who(r.Apply), WritePerson: templates.Who(r.WritePerson),
		WriteWorkspace: templates.Who(r.WriteWorkspace), Hidden: r.Hidden,
		Limits: templates.Limits{
			PerPerson: int(r.PerPerson), Workspace: int(r.Workspace), DefinitionBytes: int(r.DefinitionBytes), Parts: int(r.Parts),
			Channels: int(r.Channels),
		},
		UpdatedBy: deref(r.UpdatedBy), UpdatedAt: r.UpdatedAt,
	}, nil
}

// SetPolicy implements templates.Store.
func (s *Store) SetPolicy(ctx context.Context, p templates.Policy, from int, ev templates.ChangedEvent) error {
	in := gen.InsertPolicyParams{
		Version: safecast.IntToInt32(p.Version), Apply: string(p.Apply), WritePerson: string(p.WritePerson), WriteWorkspace: string(p.WriteWorkspace),
		Hidden: append([]string{}, p.Hidden...), PerPerson: safecast.IntToInt32(p.Limits.PerPerson), Workspace: safecast.IntToInt32(p.Limits.Workspace),
		DefinitionBytes: safecast.IntToInt32(p.Limits.DefinitionBytes), Parts: safecast.IntToInt32(p.Limits.Parts),
		Channels: safecast.IntToInt32(p.Limits.Channels), UpdatedBy: optional(p.UpdatedBy), UpdatedAt: p.UpdatedAt,
	}
	return s.changed(ctx, ev, func(ctx context.Context) error {
		var n int64
		var err error
		if from == 0 {
			n, err = s.q(ctx).InsertPolicy(ctx, in)
		} else {
			n, err = s.q(ctx).UpdatePolicy(ctx, gen.UpdatePolicyParams{
				Version: in.Version, Apply: in.Apply, WritePerson: in.WritePerson, WriteWorkspace: in.WriteWorkspace, Hidden: in.Hidden,
				PerPerson: in.PerPerson, Workspace: in.Workspace, DefinitionBytes: in.DefinitionBytes, Parts: in.Parts, Channels: in.Channels,
				UpdatedBy: in.UpdatedBy, UpdatedAt: in.UpdatedAt, FromVersion: safecast.IntToInt32(from),
			})
		}
		if err == nil && n == 0 {
			return templates.ErrVersion
		}
		return err
	})
}

// eraseAuthor deletes the templates only person sees and takes them off
// the others and the policy.
func (s *Store) eraseAuthor(ctx context.Context, person uuid.UUID) error {
	q := s.q(ctx)
	return errors.Join(q.DeletePersonWritten(ctx, &person), q.ForgetAuthor(ctx, &person), q.ForgetPolicySetter(ctx, &person))
}
