// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package shipped reads the templates a release ships (docs/explanation/templates.md, "Shipped
// and written templates"): one YAML file per definition, named after its
// id, with its texts in every language.
package shipped

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// Load reads every *.yaml of fsys, by name, as JSON and checks its form against the
// format and the workflow catalog; the owners' checks need a context and
// run in validateAssistantTemplate and the module's test of every shipped
// definition. A definition that does not hold is an error, so a broken
// one stops the build of the module.
func Load(fsys fs.FS, cat definition.Catalog) ([]definition.Definition, error) {
	names, err := fs.Glob(fsys, "*.yaml")
	if err != nil {
		return nil, err
	}
	var out []definition.Definition
	var errs []error
	for _, name := range names {
		d, err := load(fsys, name, cat)
		if err != nil {
			errs = append(errs, fmt.Errorf("shipped template %s: %w", name, err))
			continue
		}
		out = append(out, d)
	}
	return out, errors.Join(errs...)
}

func load(fsys fs.FS, name string, cat definition.Catalog) (definition.Definition, error) {
	raw, err := JSON(fsys, name)
	if err != nil {
		return definition.Definition{}, err
	}
	d, problems := definition.Check(raw, cat)
	var errs []error
	for _, p := range problems {
		errs = append(errs, fmt.Errorf("%s: %s", p.Path, p.Message))
	}
	if id := strings.TrimSuffix(path.Base(name), ".yaml"); d.ID != id {
		errs = append(errs, fmt.Errorf("/id: %q, the file's name", id))
	}
	for _, lang := range definition.Languages {
		if _, ok := d.Texts[lang]; !ok {
			errs = append(errs, fmt.Errorf("/texts/%s: a shipped template has its texts in %s", lang, strings.Join(definition.Languages, ", ")))
		}
	}
	return d, errors.Join(errs...)
}

// JSON is the YAML file name of fsys as JSON.
func JSON(fsys fs.FS, name string) ([]byte, error) {
	src, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}
	var v any
	if err := yaml.Unmarshal(src, &v); err != nil {
		return nil, err
	}
	// Sorted keys: a template's definition reads the same at every call.
	return json.Marshal(v, json.Deterministic(true))
}
