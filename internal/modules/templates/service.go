// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/shipped"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Service is the module's facade.
type Service struct {
	p       Ports
	catalog definition.Catalog
	shipped []definition.Definition
}

// NewService returns the service on p, with the shipped definitions read
// and checked for their form; one that does not hold is an error.
func NewService(p Ports) (*Service, error) {
	s := &Service{p: p, catalog: definition.NewCatalog(p.Workflows.Kinds())}
	var err error
	s.shipped, err = shipped.Load(p.Shipped, s.catalog)
	return s, err
}

// now is the time a change is stored with.
func (s *Service) now() time.Time {
	if s.p.Now != nil {
		return s.p.Now()
	}
	return time.Now()
}

// List pages through the templates the caller sees: on the first page the
// shipped ones the policy offers, by id, then the written ones, the newest
// first. next is the cursor of the following page, "" after the last.
func (s *Service) List(ctx context.Context, cursor *string, limit int) (out []Template, viewer Viewer, next string, err error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, Viewer{}, "", err
	}
	before, err := paging.Cursor(cursor, ErrInvalidInput)
	if err != nil {
		return nil, Viewer{}, "", err
	}
	pol, err := s.policy(ctx)
	if err != nil {
		return nil, Viewer{}, "", err
	}
	if before == (uuid.UUID{}) {
		out = slices.DeleteFunc(s.allShipped(), func(t Template) bool { return slices.Contains(pol.Hidden, t.ID) })
	}
	written, next, err := s.listWritten(ctx, p, before, limit)
	return append(out, written...), pol.viewer(p), next, err
}

// Get returns the template of id with its definition.
func (s *Service) Get(ctx context.Context, id string) (Template, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Template{}, err
	}
	if s.ships(id) {
		d, err := s.offered(ctx, id)
		return template(d), err
	}
	w, err := s.visible(ctx, p, id)
	if err != nil {
		return Template{}, err
	}
	return shown(p, w), nil
}

// allShipped are the templates the release ships, by id.
func (s *Service) allShipped() []Template {
	out := make([]Template, len(s.shipped))
	for i, d := range s.shipped {
		out[i] = template(d)
	}
	return out
}

func (s *Service) ships(id string) bool {
	return slices.ContainsFunc(s.shipped, func(d definition.Definition) bool { return d.ID == id })
}

// offered is the shipped template id, unless the policy hides it.
func (s *Service) offered(ctx context.Context, id string) (definition.Definition, error) {
	pol, err := s.policy(ctx)
	if err != nil {
		return definition.Definition{}, err
	}
	i := slices.IndexFunc(s.shipped, func(d definition.Definition) bool { return d.ID == id })
	if i < 0 || slices.Contains(pol.Hidden, id) {
		return definition.Definition{}, ErrNotFound
	}
	return s.shipped[i], nil
}

// Validate checks a definition without storing it: its form, its
// references and parameters and, rendered with its examples, each part
// against the module that would create it. Every problem is reported, at
// its path in the request (/definition/...).
func (s *Service) Validate(ctx context.Context, raw []byte) ([]Problem, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return nil, err
	}
	d, problems := definition.Check(raw, s.catalog)
	if len(problems) == 0 {
		// The examples are checked already, so rendering refuses none.
		parts, _ := definition.Render(d, definition.Examples(d), s.catalog)
		var err error
		problems, err = definition.CheckParts(ctx, parts, s.p.Owners)
		if err != nil {
			return nil, err
		}
	}
	for i := range problems {
		problems[i].Path = "/definition" + problems[i].Path
	}
	return problems, nil
}

func template(d definition.Definition) Template {
	return Template{ID: d.ID, Version: d.Version, Source: SourceShipped, Texts: d.Texts, Definition: d.JSON}
}

// Definition returns the checked definition of id and where it comes from,
// for a caller the policy lets apply it, within the policy's channels.
func (s *Service) Definition(ctx context.Context, id string) (definition.Definition, Source, error) {
	p, pol, err := s.member(ctx)
	if err == nil && !pol.Apply.allows(p) {
		err = ErrForbidden
	}
	if err != nil {
		return definition.Definition{}, "", err
	}
	source := SourceShipped
	var d definition.Definition
	if s.ships(id) {
		d, err = s.offered(ctx, id)
	} else {
		source = SourceWritten
		d, err = s.checked(ctx, p, id)
	}
	d.MaxChannels = pol.Limits.Channels
	return d, source, err
}

// checked is the written template id by the catalog of this release, whose
// kinds and fields may differ from those it was written with.
func (s *Service) checked(ctx context.Context, p identity.Principal, id string) (definition.Definition, error) {
	w, err := s.visible(ctx, p, id)
	if err != nil {
		return definition.Definition{}, err
	}
	d, problems := definition.Check(w.Definition, s.catalog)
	if len(problems) > 0 {
		return definition.Definition{}, &Invalid{Problems: problems}
	}
	return d, nil
}

// Catalog is the workflow catalog's field types the definitions are
// checked and rendered with.
func (s *Service) Catalog() definition.Catalog { return s.catalog }
