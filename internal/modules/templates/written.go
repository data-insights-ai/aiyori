// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates

// Written templates (docs/explanation/templates.md, "Shipped and written
// templates"): what a member of the workspace stores, for themselves or
// for everyone, and hands to another workspace as a file.

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Scope is who sees a written template.
type Scope string

// The scopes: its author alone, or everyone but guests.
const (
	ScopePerson    Scope = "person"
	ScopeWorkspace Scope = "workspace"
)

// Written is a template a member wrote.
type Written struct {
	ID    uuid.UUID
	Scope Scope
	// AuthorID is zero once the author's account was deleted.
	AuthorID uuid.UUID
	Version  int
	Texts    map[string]Texts
	// Definition is the definition as JSON, its version Version; a list
	// leaves it out.
	Definition           []byte
	CreatedAt, UpdatedAt time.Time
}

// event is w's change, for whoever sees it; before is who saw it until now.
func (w Written) event(before Scope) ChangedEvent {
	ev := ChangedEvent{TemplateID: w.ID}
	if w.Scope == ScopePerson && before != ScopeWorkspace {
		ev.Only = w.AuthorID
	}
	return ev
}

// Store keeps the written templates and the policy; internal/postgres
// implements it. A lookup that finds nothing returns ErrNotFound; each
// write puts its event into the transaction of its row.
type Store interface {
	// InsertWritten stores w unless its author or the workspace has as many
	// as l allows (ErrLimit).
	InsertWritten(ctx context.Context, w Written, l Limits, ev ChangedEvent) error
	// UpdateWritten stores w in the place of version from (ErrVersion when
	// another is there); published says it becomes a workspace's, for which
	// l holds (ErrLimit).
	UpdateWritten(ctx context.Context, w Written, from int, published bool, l Limits, ev ChangedEvent) error
	// DeleteWritten deletes id at version (ErrVersion when it is at another
	// or gone).
	DeleteWritten(ctx context.Context, id uuid.UUID, version int, ev ChangedEvent) error
	Written(ctx context.Context, id uuid.UUID) (Written, error)
	// VisibleWritten lists, newest first and without their definitions, up
	// to limit templates with an id below before (zero: from the newest)
	// that are the workspace's or viewer's own.
	VisibleWritten(ctx context.Context, viewer, before uuid.UUID, limit int) ([]Written, error)
	// WrittenBy lists a person's, oldest first, with their definitions.
	WrittenBy(ctx context.Context, person uuid.UUID) ([]Written, error)
	// Policy is DefaultPolicy until one is set.
	Policy(ctx context.Context) (Policy, error)
	// SetPolicy stores p in the place of version from (ErrVersion when
	// another is there).
	SetPolicy(ctx context.Context, p Policy, from int, ev ChangedEvent) error
}

// Create stores a definition the caller wrote or imports, checked as
// Validate checks it, as version 1 of a template with an id of its own.
func (s *Service) Create(ctx context.Context, scope Scope, raw []byte) (Template, error) {
	p, pol, err := s.writer(ctx, scope)
	if err != nil {
		return Template{}, err
	}
	w := Written{ID: uuid.NewV7(), Scope: scope, AuthorID: p.UserID, Version: 1, CreatedAt: s.now()}
	w.UpdatedAt = w.CreatedAt
	if err := s.define(ctx, &w, raw, pol.Limits); err != nil {
		return Template{}, err
	}
	if err := s.p.Store.InsertWritten(ctx, w, pol.Limits, w.event(w.Scope)); err != nil {
		return Template{}, err
	}
	s.recordWritten(ctx, p, audit.AssistantTemplateCreated, w)
	return shown(p, w), nil
}

// Update stores a definition as the next version of the written template
// id, whose version from the caller read, and with a scope sets who sees
// it, which is its author's alone to say.
func (s *Service) Update(ctx context.Context, id string, from int, scope Scope, raw []byte) (Template, error) {
	p, w, err := s.manageable(ctx, id)
	if err != nil {
		return Template{}, err
	}
	if w.Version != from {
		return Template{}, ErrVersion
	}
	before := w.Scope
	if scope != "" {
		w.Scope = scope
	}
	if w.Scope != before && w.AuthorID != p.UserID {
		return Template{}, ErrForbidden
	}
	p, pol, err := s.writer(ctx, w.Scope)
	if err != nil {
		return Template{}, err
	}
	w.Version, w.UpdatedAt = from+1, s.now()
	if err := s.define(ctx, &w, raw, pol.Limits); err != nil {
		return Template{}, err
	}
	published := w.Scope == ScopeWorkspace && before != ScopeWorkspace
	if err := s.p.Store.UpdateWritten(ctx, w, from, published, pol.Limits, w.event(before)); err != nil {
		return Template{}, err
	}
	s.recordWritten(ctx, p, audit.AssistantTemplateChanged, w)
	return shown(p, w), nil
}

// Delete deletes the written template id; what was applied from it stays.
// One changed meanwhile is read again, as it may be out of the caller's
// reach now.
func (s *Service) Delete(ctx context.Context, id string) error {
	for {
		p, w, err := s.manageable(ctx, id)
		if err != nil {
			return err
		}
		err = s.p.Store.DeleteWritten(ctx, w.ID, w.Version, w.event(w.Scope))
		if errors.Is(err, ErrVersion) && ctx.Err() == nil {
			continue
		}
		if err == nil {
			s.recordWritten(ctx, p, audit.AssistantTemplateDeleted, w)
		}
		return err
	}
}

// WrittenBy are the templates a person wrote, for their export.
func (s *Service) WrittenBy(ctx context.Context, person uuid.UUID) ([]Written, error) {
	return s.p.Store.WrittenBy(ctx, person)
}

// writer is the caller, once the policy lets them write templates of scope.
func (s *Service) writer(ctx context.Context, scope Scope) (identity.Principal, Policy, error) {
	p, pol, err := s.member(ctx)
	if err != nil {
		return identity.Principal{}, Policy{}, err
	}
	if scope != ScopePerson && scope != ScopeWorkspace {
		return identity.Principal{}, Policy{}, fmt.Errorf("%w: scope: person or workspace", ErrInvalidInput)
	}
	if !pol.mayWrite(p, scope) {
		return identity.Principal{}, Policy{}, ErrForbidden
	}
	return p, pol, nil
}

// member is the caller, who is no guest, with the policy.
func (s *Service) member(ctx context.Context) (identity.Principal, Policy, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, Policy{}, err
	}
	if p.Role == identity.RoleGuest {
		return identity.Principal{}, Policy{}, ErrForbidden
	}
	pol, err := s.policy(ctx)
	return p, pol, err
}

// define checks raw within l and makes it w's definition at w's version.
func (s *Service) define(ctx context.Context, w *Written, raw []byte, l Limits) error {
	var fields map[string]any
	err := json.Unmarshal(raw, &fields)
	if err == nil && fields != nil {
		// The version is counted here, whatever the file says.
		fields["version"] = w.Version
		raw, err = json.Marshal(fields, json.Deterministic(true))
	}
	if err != nil {
		return fmt.Errorf("%w: definition: no JSON object", ErrInvalidInput)
	}
	problems := l.problems(raw, fields)
	if len(problems) == 0 {
		if problems, err = s.Validate(ctx, raw); err != nil {
			return err
		}
	}
	if len(problems) > 0 {
		return &Invalid{Problems: problems}
	}
	d, _ := definition.Check(raw, s.catalog)
	w.Definition, w.Texts = raw, d.Texts
	return nil
}

// visible is the written template id, for a caller who sees it.
func (s *Service) visible(ctx context.Context, p identity.Principal, id string) (Written, error) {
	parsed, err := uuid.Parse(id)
	if err != nil || p.Role == identity.RoleGuest {
		return Written{}, ErrNotFound
	}
	w, err := s.p.Store.Written(ctx, parsed)
	if err == nil && w.Scope != ScopeWorkspace && w.AuthorID != p.UserID {
		return Written{}, ErrNotFound
	}
	return w, err
}

// manageable is the written template id, for a caller who may change it.
func (s *Service) manageable(ctx context.Context, id string) (identity.Principal, Written, error) {
	p, _, err := s.member(ctx)
	if err != nil {
		return identity.Principal{}, Written{}, err
	}
	w, err := s.visible(ctx, p, id)
	if errors.Is(err, ErrNotFound) && s.ships(id) {
		return identity.Principal{}, Written{}, ErrForbidden
	}
	if err == nil && !manages(p, w) {
		err = ErrForbidden
	}
	return p, w, err
}

// manages says whether p may change and delete w: its author, and an
// admin one of the workspace.
func manages(p identity.Principal, w Written) bool {
	return w.AuthorID == p.UserID || w.Scope == ScopeWorkspace && p.ActsAsAdmin()
}

// listWritten are the written templates the caller sees, a page at a time.
func (s *Service) listWritten(ctx context.Context, p identity.Principal, before uuid.UUID, limit int) (out []Template, next string, err error) {
	if p.Role == identity.RoleGuest {
		return nil, "", nil
	}
	limit = paging.Limit(limit)
	ws, err := s.p.Store.VisibleWritten(ctx, p.UserID, before, limit+1)
	if err != nil {
		return nil, "", err
	}
	if len(ws) > limit {
		ws = ws[:limit]
		next = ws[limit-1].ID.String()
	}
	for _, w := range ws {
		out = append(out, shown(p, w))
	}
	return out, next, nil
}

// shown is w as p sees it.
func shown(p identity.Principal, w Written) Template {
	return Template{
		ID: w.ID.String(), Version: w.Version, Source: SourceWritten, Texts: w.Texts, Definition: w.Definition,
		Scope: w.Scope, AuthorID: w.AuthorID, Manageable: manages(p, w), UpdatedAt: w.UpdatedAt,
	}
}

// recordWritten audits a written template's change by identifiers.
func (s *Service) recordWritten(ctx context.Context, p identity.Principal, action audit.Action, w Written) {
	s.p.Audit.Record(ctx, audit.Entry{
		Action: action, Target: "assistant-templates/" + w.ID.String(), Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"scope": string(w.Scope), "version": strconv.Itoa(w.Version)},
	})
}
