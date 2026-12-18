// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates

import (
	"context"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/shipped"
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

// List returns the templates the caller may apply, by id: the shipped ones.
func (s *Service) List(ctx context.Context) ([]Template, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return nil, err
	}
	out := make([]Template, len(s.shipped))
	for i, d := range s.shipped {
		out[i] = template(d)
	}
	return out, nil
}

// Get returns the template of id with its definition.
func (s *Service) Get(ctx context.Context, id string) (Template, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return Template{}, err
	}
	i := slices.IndexFunc(s.shipped, func(d definition.Definition) bool { return d.ID == id })
	if i < 0 {
		return Template{}, ErrNotFound
	}
	return template(s.shipped[i]), nil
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
		problems, err = definition.CheckParts(ctx, parts, s.p.Workflows, s.p.Skills)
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

// Definition returns the checked definition of id, for applying it.
func (s *Service) Definition(ctx context.Context, id string) (definition.Definition, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return definition.Definition{}, err
	}
	i := slices.IndexFunc(s.shipped, func(d definition.Definition) bool { return d.ID == id })
	if i < 0 {
		return definition.Definition{}, ErrNotFound
	}
	return s.shipped[i], nil
}

// Catalog is the workflow catalog's field types the definitions are
// checked and rendered with.
func (s *Service) Catalog() definition.Catalog { return s.catalog }
