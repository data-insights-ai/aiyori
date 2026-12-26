// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package templates is the templates module (docs/explanation/templates.md,
// docs/adr/0018-feature-modules.md): a template names, for one use, an
// assistant and the parts around it, and owns no engine. This package is
// its facade: the templates, their check and the ports to the modules
// that own the parts. The definition, its check and rendering are
// internal/definition; the shipped templates internal/shipped.
package templates

import (
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// ModuleName is the module's name: its schema, fragment and kill switch.
const ModuleName = "templates"

// Source is where a template comes from.
type Source string

// The sources (docs/explanation/templates.md, "Shipped and written
// templates"): a template the release ships, or one a member wrote.
const (
	SourceShipped Source = "shipped"
	SourceWritten Source = "written"
)

// Texts are a template's title, summary and parameter labels in one
// language.
type Texts = definition.Texts

// Template is a template with its definition as JSON.
type Template struct {
	ID      string
	Version int
	Source  Source
	// Texts are by language (en, de, es).
	Texts      map[string]Texts
	Definition []byte
	// Scope, AuthorID (zero once their account was deleted), Manageable
	// (the caller may change and delete it) and UpdatedAt are a written
	// template's.
	Scope      Scope
	AuthorID   uuid.UUID
	Manageable bool
	UpdatedAt  time.Time
}

// Problem is one thing wrong with a definition, at its JSON pointer in
// the request (/definition/parts/2/definition/steps/0/text), in the codes
// of a workflow's problems.
type Problem = workflows.Problem
