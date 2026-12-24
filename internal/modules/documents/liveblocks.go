// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

// LiveBlocks are the kinds of live block documents hold: what the core and
// each module bring (module.Core.LiveBlocks). The module knows no more of
// one than its kind, its operation and its parameters' schema.
type LiveBlocks struct {
	offered func() []module.OfferedLiveBlock
	schemas func() (map[string]*jsonschema.Schema, error)
}

// NewLiveBlocks reads the kinds from offered when they are first asked
// for, once every module is built; nil offers none.
func NewLiveBlocks(offered func() []module.OfferedLiveBlock) *LiveBlocks {
	if offered == nil {
		offered = func() []module.OfferedLiveBlock { return nil }
	}
	return &LiveBlocks{offered: offered, schemas: sync.OnceValues(func() (map[string]*jsonschema.Schema, error) {
		out := map[string]*jsonschema.Schema{}
		for _, l := range offered() {
			s, err := compiled(l.Params)
			if err != nil {
				return nil, fmt.Errorf("documents: live block %s: %w", l.Kind, err)
			}
			out[l.Kind] = s
		}
		return out, nil
	})}
}

// Check compiles every kind's parameters; an error is a module's mistake.
func (b *LiveBlocks) Check() error {
	_, err := b.schemas()
	return err
}

// All are the kinds, each with whether its module is on now.
func (b *LiveBlocks) All() []module.OfferedLiveBlock { return b.offered() }

// Operation is the operation that answers a kind; "" for an unknown one.
func (b *LiveBlocks) Operation(kind string) string {
	all := b.offered()
	i := slices.IndexFunc(all, func(l module.OfferedLiveBlock) bool { return l.Kind == kind })
	if i < 0 {
		return ""
	}
	return all[i].Operation
}

// check says why a document may not hold a block of kind with params, in
// words a person reads. One of a switched-off module is taken: it shows
// again once the module is on.
func (b *LiveBlocks) check(kind string, params map[string]any) error {
	schemas, err := b.schemas()
	if err != nil {
		return err
	}
	s := schemas[kind]
	if s == nil {
		return errors.New("a live block is of a kind no module brings")
	}
	if params == nil {
		params = map[string]any{}
	}
	err = s.Validate(params)
	if invalid, ok := errors.AsType[*jsonschema.ValidationError](err); ok {
		return fmt.Errorf("the live block %s: %s", kind, reason(invalid))
	}
	return err
}

// reason is the first thing wrong, without the schema's address.
func reason(e *jsonschema.ValidationError) string {
	for len(e.Causes) > 0 {
		e = e.Causes[0]
	}
	why := e.ErrorKind.LocalizedString(message.NewPrinter(language.English))
	if at := strings.Join(e.InstanceLocation, "."); at != "" {
		return at + ": " + why
	}
	return why
}

// compiled is a parameters' schema, which refers to nothing outside itself.
func compiled(schema map[string]any) (*jsonschema.Schema, error) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	const name = "urn:aiyori:live-block"
	c := jsonschema.NewCompiler()
	c.UseLoader(jsonschema.SchemeURLLoader{}) // no scheme: nothing is loaded
	c.AssertFormat()
	if err := c.AddResource(name, doc); err != nil {
		return nil, err
	}
	return c.Compile(name)
}

// LiveBlocks are the kinds of live block a document may hold.
func (s *Service) LiveBlocks() []module.OfferedLiveBlock { return s.live.All() }

// Markdown is a document's text as Markdown, its live blocks as links named
// after the operations that answer them.
func (s *Service) Markdown(tree engine.Doc) string { return tree.Markdown(s.live.Operation) }

// params are the parameters of a live block's link as its kind takes them
// (engine.Parameters): a query holds text alone, the schema says what each
// is. What it does not name stays text, which check then refuses.
func (b *LiveBlocks) params(kind string, query url.Values) map[string]any {
	all := b.offered()
	i := slices.IndexFunc(all, func(l module.OfferedLiveBlock) bool { return l.Kind == kind })
	if i < 0 {
		return textParams(query)
	}
	properties, _ := all[i].Params["properties"].(map[string]any)
	out := map[string]any{}
	for name, values := range query {
		schema, _ := properties[name].(map[string]any)
		if schema["type"] != "array" {
			out[name] = typed(schema, values[0])
			continue
		}
		items, _ := schema["items"].(map[string]any)
		list := make([]any, len(values))
		for i, v := range values {
			list[i] = typed(items, v)
		}
		out[name] = list
	}
	return out
}

func textParams(query url.Values) map[string]any {
	out := map[string]any{}
	for name := range query {
		out[name] = query.Get(name)
	}
	return out
}

// typed is a value of a query as schema has it, text where it is none.
func typed(schema map[string]any, v string) any {
	switch schema["type"] {
	case "integer", "number", "boolean", "object":
		var out any
		if json.Unmarshal([]byte(v), &out) == nil {
			return out
		}
	}
	return v
}
