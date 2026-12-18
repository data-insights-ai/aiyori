// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shipped_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/shipped"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

func catalog() definition.Catalog {
	return definition.NewCatalog(workflows.NewService(workflows.Ports{}).Kinds())
}

func TestTheShippedDefinitionsLoad(t *testing.T) {
	ds, err := shipped.Load(definitions.FS, catalog())
	if err != nil || len(ds) == 0 {
		t.Fatalf("loaded %d: %v", len(ds), err)
	}
}

// A shipped definition is named after its id and has its texts in every
// language; one that is not stops the load, naming its file and field.
func TestAShippedDefinitionIsNamedAfterItsIdInEveryLanguage(t *testing.T) {
	src, err := definitions.FS.ReadFile("daily-standup.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ file, from, to, want string }{
		"another name":    {"standup.yaml", "", "", "standup.yaml: /id"},
		"no German texts": {"daily-standup.yaml", "\n  de:\n", "\n  xx:\n", "/texts/de"},
	} {
		yaml := strings.Replace(string(src), c.from, c.to, 1)
		_, err := shipped.Load(fstest.MapFS{c.file: {Data: []byte(yaml)}}, catalog())
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
