// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// ErrUncheckable says a tool's schema does not compile, or refers to
// something outside itself, so no input of it can be checked.
var ErrUncheckable = errors.New("the tool's input schema cannot be checked")

// CheckInput checks input against s's schema in full (JSON Schema 2020-12
// unless the schema names its draft). rho-llm's ValidateToolCall checks
// only top-level required, type and enum, too little where the provider
// never saw the schema. A schema is never fetched from elsewhere: a $ref
// to a URL or a file makes it ErrUncheckable. Any other error says what
// of input does not match.
func (s ToolSpec) CheckInput(input map[string]any) error {
	schema, err := compiled(s.Schema)
	if err != nil {
		return ErrUncheckable
	}
	doc, err := jsonDoc(input)
	if err != nil {
		return fmt.Errorf("the input is not JSON: %w", err)
	}
	return schema.Validate(doc)
}

// compiled is schema compiled with no loader.
func compiled(schema map[string]any) (*jsonschema.Schema, error) {
	if schema == nil {
		schema = map[string]any{}
	}
	doc, err := jsonDoc(schema)
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.UseLoader(noLoader{})
	// Absolute: a relative name resolves to file://<working directory>,
	// which an error the model reads would show.
	const url = "urn:aiyori:tool-input"
	if err := c.AddResource(url, doc); err != nil {
		return nil, err
	}
	return c.Compile(url)
}

// jsonDoc is v as the validator reads JSON, numbers exact.
func jsonDoc(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(raw))
}

// noLoader loads no schema from anywhere.
type noLoader struct{}

func (noLoader) Load(string) (any, error) {
	return nil, errors.New("a tool's schema refers to nothing outside itself")
}
