// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"bytes"
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/features/featurestest"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
)

// A document keeps a live block for good, and each reader's client calls
// its operation: that is a GET of the contract, whose required parameters
// the block stores under their names.
func TestALiveBlockNamesAnOperationAndWhatItNeeds(t *testing.T) {
	t.Parallel()
	built, err := module.BuildAll(featurestest.List(), &module.Env{}, moduletest.Core(t))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	kinds := liveBlocksOf(built, func(string) bool { return true })
	compiler := jsonschema.NewCompiler()
	for _, l := range kinds {
		if err := compiles(compiler, l); err != nil {
			t.Errorf("%s: its parameters: %v", l.Kind, err)
		}
		params := operationParams(spec, l.Operation)
		if params == nil {
			t.Errorf("%s: the contract reads nothing with %q", l.Kind, l.Operation)
		}
		required := map[any]bool{}
		names, _ := l.Params["required"].([]any)
		for _, name := range names {
			required[name] = true
		}
		for _, p := range params {
			if p.Value.Required && !required[p.Value.Name] {
				t.Errorf("%s: %s needs %s, which the block need not hold", l.Kind, l.Operation, p.Value.Name)
			}
		}
	}
}

// compiles says what is wrong with the schema of a kind's parameters.
func compiles(c *jsonschema.Compiler, l module.OfferedLiveBlock) error {
	raw, err := json.Marshal(l.Params)
	if err != nil {
		return err
	}
	schema, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	if err := c.AddResource("urn:"+l.Kind, schema); err != nil {
		return err
	}
	_, err = c.Compile("urn:" + l.Kind)
	return err
}

// operationParams are the parameters of a GET by its id, whose first
// letter the embedded contract writes large; nil for none.
func operationParams(spec *openapi3.T, id string) openapi3.Parameters {
	for _, path := range spec.Paths.Map() {
		if op := path.GetOperation(http.MethodGet); op != nil && strings.EqualFold(op.OperationID, id) {
			return append(append(openapi3.Parameters{}, path.Parameters...), op.Parameters...)
		}
	}
	return nil
}

// Documents hear of a switched-off module's live blocks too, marked off.
func TestLiveBlocksOfASwitchedOffModuleAreMarked(t *testing.T) {
	t.Parallel()
	kind := func(name string) module.Built {
		return module.Built{Module: module.Module{Name: name}, Provides: module.Provides{LiveBlocks: []module.LiveBlock{{Kind: name}}}}
	}
	got := liveBlocksOf([]module.Built{kind("memory"), kind("charts")}, func(name string) bool { return name != "charts" })
	own := got[len(module.CoreLiveBlocks()):]
	if len(own) != 2 || !own[0].On || own[1].On || own[1].Kind != "charts" {
		t.Errorf("got %+v", got)
	}
}
