// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// A kind of live block is whole and its module's alone, or nothing starts.
func TestALiveBlockIsWholeAndItsModulesAlone(t *testing.T) {
	good := module.LiveBlock{Kind: "entries", Operation: "listEntries", Description: "Entries.", Params: map[string]any{"additionalProperties": false}}
	with := func(name string, l module.LiveBlock) module.Module {
		return built(name, nil, module.Provides{Personal: module.Personal{None: "nothing"}, LiveBlocks: []module.LiveBlock{l}})
	}
	if _, err := module.BuildAll([]module.Module{with("a", good)}, &module.Env{}, module.Core{}); err != nil {
		t.Errorf("a whole one: %v", err)
	}
	if _, err := module.BuildAll([]module.Module{with("a", good), with("b", good)}, &module.Env{}, module.Core{}); err == nil {
		t.Error("two modules brought the same kind")
	}
	for name, change := range map[string]func(*module.LiveBlock){
		"a kind with a slash": func(l *module.LiveBlock) { l.Kind = "a/b" },
		"no operation":        func(l *module.LiveBlock) { l.Operation = "" },
		"no description":      func(l *module.LiveBlock) { l.Description = "" },
		"open parameters":     func(l *module.LiveBlock) { l.Params = map[string]any{"type": "object"} },
	} {
		l := good
		change(&l)
		if _, err := module.BuildAll([]module.Module{with("a", l)}, &module.Env{}, module.Core{}); err == nil {
			t.Errorf("%s was built", name)
		}
	}
}
