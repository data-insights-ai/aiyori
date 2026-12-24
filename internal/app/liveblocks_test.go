// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/features/featurestest"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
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
	for _, l := range kinds {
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
	if err := documents.NewLiveBlocks(func() []module.OfferedLiveBlock { return kinds }).Check(); err != nil {
		t.Error(err)
	}
}

// operationParams are the parameters of a GET by its id; nil for none.
func operationParams(spec *openapi3.T, id string) openapi3.Parameters {
	for _, path := range spec.Paths.Map() {
		if op := path.GetOperation(http.MethodGet); op != nil && op.OperationID == id {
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
	if len(got) != 2 || !got[0].On || got[1].On || got[1].Kind != "charts" {
		t.Errorf("got %+v", got)
	}
}
