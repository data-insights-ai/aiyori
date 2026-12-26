// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// moduleEdges is every feature module another one may import, by any of
// its packages outside _test.go files (wire and fakes included). The list
// exists so a dependency between modules is a decision someone made and a
// reviewer sees, not a side effect of a convenient import: each edge ties
// the two modules' releases, tests and shutdown order together
// (docs/adr/0018-feature-modules.md). An edge nobody uses any more is
// deleted from it.
var moduleEdges = map[string][]string{
	"assistant":         {"connectors", "invocations", "memory", "reminders"},
	"datasets":          {"connectors"},
	"google":            {"connectors"},
	"imports":           {"emoji"},
	"integrations":      {"invocations"},
	"meetings":          {"connectors", "google"},
	"memory":            {"reminders"},
	"scheduledmessages": {"drafts", "reminders"},
	"scim":              {"groups"},
	"templates":         {"assistant", "datasets", "documents", "workflows"},
	"workflows":         {"connectors", "datasets", "documents", "integrations", "invocations", "memory", "reminders"},
}

// genericModules serve every provider through a port and never know one;
// providerModules plug an outside service into them, or build on one:
// templates bundles an assistant with its parts (docs/explanation/templates.md),
// datasets calls a reader's own connections (docs/explanation/data-sets.md)
// and a workflow's step calls a connector's tool (docs/explanation/workflows.md).
var (
	genericModules  = []string{"assistant", "connectors", "mcp"}
	providerModules = []string{"datasets", "google", "meetings", "templates", "workflows"}
)

const graphRule = "the module graph (internal/checks/modulegraph_test.go, moduleEdges)"

func TestModulesImportOnlyListedModules(t *testing.T) {
	root := openRoot(t)
	got := moduleGraph(t, root)
	for from, tos := range got {
		for to, file := range tos {
			if !slices.Contains(moduleEdges[from], to) {
				t.Errorf("%s imports module %s, an edge %s does not list: add %q to moduleEdges[%q] deliberately, "+
					"with the reviewer's consent, or reach it through a port of the core; the list makes every coupling of two modules a decision",
					file, to, graphRule, to, from)
			}
		}
	}
	for from, tos := range moduleEdges {
		for _, to := range tos {
			if _, ok := got[from][to]; !ok {
				t.Errorf("%s: moduleEdges lists %s → %s, which no code uses any more: delete it", graphRule, from, to)
			}
		}
	}
}

func TestGenericModulesKnowNoProvider(t *testing.T) {
	for _, generic := range genericModules {
		for _, chain := range reachable(generic) {
			if slices.Contains(providerModules, chain[len(chain)-1]) {
				t.Errorf("%s: generic module %s reaches provider %s (%s); a generic module reaches providers only through the port they implement",
					graphRule, generic, chain[len(chain)-1], strings.Join(chain, " → "))
			}
		}
	}
	// A module that plugs into a generic one is a provider, so a new one
	// cannot slip past the rule above unlisted.
	for from, tos := range moduleEdges {
		if slices.Contains(genericModules, from) || slices.Contains(providerModules, from) {
			continue
		}
		for _, to := range tos {
			if slices.Contains(genericModules, to) {
				t.Errorf("%s: %s imports generic module %s, so it is a provider: add it to providerModules", graphRule, from, to)
			}
		}
	}
}

// moduleGraph maps each module to the other modules its non-test files
// import, with one importing file per edge for the message.
func moduleGraph(t *testing.T, root *os.Root) map[string]map[string]string {
	t.Helper()
	graph := map[string]map[string]string{}
	for _, f := range sourceFiles(t, root, ".go") {
		rest, ok := strings.CutPrefix(f.Path, modulesDir+"/")
		if !ok || strings.HasSuffix(f.Path, "_test.go") {
			continue
		}
		from, _, _ := strings.Cut(rest, "/")
		for _, imported := range imports(t, root, f.Path) {
			inner, ok := strings.CutPrefix(imported, goModule+modulesDir+"/")
			if !ok {
				continue
			}
			to, _, _ := strings.Cut(inner, "/")
			if to == from {
				continue
			}
			if graph[from] == nil {
				graph[from] = map[string]string{}
			}
			if _, seen := graph[from][to]; !seen {
				graph[from][to] = f.Path
			}
		}
	}
	return graph
}

func TestTheModuleEdgesAreSorted(t *testing.T) {
	for _, from := range slices.Sorted(maps.Keys(moduleEdges)) {
		if tos := moduleEdges[from]; !slices.IsSorted(tos) {
			t.Errorf("moduleEdges[%q] is not sorted: %v", from, tos)
		}
	}
}

// reachable is every module from reaches along moduleEdges, directly or
// through others, each with the first chain of imports found to it: a
// generic module that imports memory also builds on what memory imports.
func reachable(from string) [][]string {
	var out [][]string
	seen := map[string]bool{from: true}
	queue := [][]string{{from}}
	for len(queue) > 0 {
		chain := queue[0]
		queue = queue[1:]
		for _, to := range moduleEdges[chain[len(chain)-1]] {
			if seen[to] {
				continue
			}
			seen[to] = true
			next := append(slices.Clone(chain), to)
			out = append(out, next)
			queue = append(queue, next)
		}
	}
	return out
}
