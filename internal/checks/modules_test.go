// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The rules of docs/adr/0018-feature-modules.md that neither the compiler
// nor depguard can state: a module needs no central edit but its line in
// the module list, and a package stays one domain a reader can hold.

const (
	goModule       = "github.com/data-insights-ai/aiyori/"
	modulesDir     = "internal/modules"
	moduleList     = "internal/app/features"
	moduleTestList = "internal/app/features/featurestest"
	// maxPackage is a domain package's limit; an adapter's (postgres,
	// httpapi, jobs) and a package of fakes (…test) may hold one file per table,
	// endpoint group or port, up to maxAdapter.
	maxPackage  = 20
	maxAdapter  = 25
	fragmentDir = "api/modules"
)

func TestPackagesStayOneDomain(t *testing.T) {
	root := openRoot(t)
	counts := map[string]int{}
	for _, f := range sourceFiles(t, root, ".go") {
		if !f.Generated && !strings.HasSuffix(f.Path, "_test.go") {
			counts[path.Dir(f.Path)]++
		}
	}
	for dir, n := range counts {
		if limit := packageLimit(dir); n > limit {
			t.Errorf("%s has %d source files, the limit is %d: split it into sub-packages by domain first", dir, n, limit)
		}
	}
}

// packageLimit is how many source files the package in dir may hold.
func packageLimit(dir string) int {
	switch base := path.Base(dir); {
	case base == "postgres", base == "httpapi", base == "jobs", strings.HasSuffix(base, "test"):
		return maxAdapter
	default:
		return maxPackage
	}
}

// technical are names of a kind of code, not of a domain: a package so
// named collects anything (AGENTS.md, Structure).
var technical = map[string]bool{
	"common": true, "helpers": true, "helper": true, "lib": true, "misc": true,
	"shared": true, "types": true, "util": true, "utils": true, "base": true,
}

func TestPackagesAreNamedForADomain(t *testing.T) {
	root := openRoot(t)
	seen := map[string]bool{}
	for _, f := range sourceFiles(t, root, ".go") {
		dir := path.Dir(f.Path)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		if technical[path.Base(dir)] {
			t.Errorf("%s is named after a kind of code; name it after its domain", dir)
		}
	}
}

// modules are the module directories under internal/modules.
func modules(t *testing.T, root *os.Root) []string {
	t.Helper()
	entries, err := fs.ReadDir(root.FS(), modulesDir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// Only the module list imports a module's wire package, only the test
// module list its wiretest; the core imports
// no module at all; a module imports another only by its root package or
// its fakes.
func TestOnlyTheModuleListKnowsTheModules(t *testing.T) {
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".go") {
		for _, imported := range imports(t, root, f.Path) {
			rest, ok := strings.CutPrefix(imported, goModule+modulesDir+"/")
			if !ok {
				continue
			}
			if problem := moduleImport(path.Dir(f.Path), rest); problem != "" {
				t.Errorf("%s imports %s: %s", f.Path, imported, problem)
			}
		}
	}
}

// moduleImport says what is wrong with dir importing internal/modules/rest.
func moduleImport(dir, rest string) string {
	name, inner, _ := strings.Cut(rest, "/")
	own := dir == modulesDir+"/"+name || strings.HasPrefix(dir, modulesDir+"/"+name+"/")
	switch {
	case own:
		return ""
	case inner == "wire/wiretest":
		if dir != moduleTestList {
			return "only the test module list (" + moduleTestList + ") imports a module's wiretest"
		}
		return ""
	case inner == "wire":
		if dir != moduleList {
			return "only the module list (" + moduleList + ") imports a module's wire package"
		}
		return ""
	case !strings.HasPrefix(dir, modulesDir+"/"):
		return "the core asks modules through internal/module; only the module list names them"
	case inner != "" && inner != name+"test":
		return "a module uses another by its root package (types, ports, service) or its fakes"
	}
	return ""
}

func imports(t *testing.T, root *os.Root, file string) []string {
	t.Helper()
	src, err := root.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), file, src, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, spec := range parsed.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

// Every module has its composition root, its contract fragment and its
// line in the list, and every fragment has its module.
func TestEveryModuleIsWholeAndListed(t *testing.T) {
	root := openRoot(t)
	list := read(t, root, moduleList+"/features.go")
	names := modules(t, root)
	for _, name := range names {
		for _, want := range []string{modulesDir + "/" + name + "/wire/module.go", fragmentDir + "/" + name + ".yaml"} {
			if _, err := root.Stat(want); err != nil {
				t.Errorf("module %s has no %s", name, want)
			}
		}
		if !strings.Contains(list, `"`+goModule+modulesDir+"/"+name+`/wire"`) {
			t.Errorf("module %s is not in the module list (%s)", name, moduleList)
		}
	}
	fragments, err := fs.Glob(root.FS(), fragmentDir+"/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fragments {
		if name := strings.TrimSuffix(path.Base(f), ".yaml"); !slices.Contains(names, name) {
			t.Errorf("%s has no module %s/%s", f, modulesDir, name)
		}
	}
}

// fragmentPath is a path of a fragment's operations.
var fragmentPath = regexp.MustCompile(`(?m)^  (/[^:]+):$`)

// No central file names a module: depguard's rules are generic, the
// Caddyfile and the Prometheus rules carry a module's routes only in what
// make generate writes, and internal/app (but the module list) takes them
// from the contract.
func TestNoCentralFileNamesAModule(t *testing.T) {
	root := openRoot(t)
	central := centralFiles(t, root)
	lint := read(t, root, ".golangci.yml")
	for _, name := range modules(t, root) {
		if strings.Contains(lint, modulesDir+"/"+name) {
			t.Errorf(".golangci.yml names module %s; write the rule for every module", name)
		}
		for _, m := range fragmentPath.FindAllStringSubmatch(read(t, root, fragmentDir+"/"+name+".yaml"), -1) {
			central.check(t, name, "/api/v1"+m[1])
		}
	}
}

// central are the hand-written files that must not name a module's route.
type central struct {
	caddy, rules string
	app          map[string]string // internal/app's Go files but the module list's, by path
}

func centralFiles(t *testing.T, root *os.Root) central {
	t.Helper()
	c := central{
		caddy: handWritten(read(t, root, "deploy/web/Caddyfile")),
		rules: read(t, root, "deploy/compose/prometheus/rules.tmpl.yml"),
		app:   map[string]string{},
	}
	for _, f := range sourceFiles(t, root, ".go") {
		if strings.HasPrefix(f.Path, "internal/app/") && !strings.HasPrefix(f.Path, moduleList+"/") {
			c.app[f.Path] = read(t, root, f.Path)
		}
	}
	return c
}

func (c central) check(t *testing.T, name, route string) {
	t.Helper()
	if strings.Contains(c.rules, route+`|`) || strings.Contains(c.rules, route+`"`) {
		t.Errorf("rules.tmpl.yml names %s of module %s; x-stream in its fragment does", route, name)
	}
	if regexp.MustCompile(regexp.QuoteMeta(caddyPath(route)) + `(\s|$)`).MatchString(c.caddy) {
		t.Errorf("the Caddyfile names %s of module %s; x-body-limit in its fragment does", route, name)
	}
	named := routeLiterals(route)
	for f, src := range c.app {
		if !slices.ContainsFunc(named, func(r *regexp.Regexp) bool { return !r.MatchString(src) }) {
			t.Errorf("%s names %s of module %s; the module's fragment and wire package do", f, route, name)
		}
	}
}

// handWritten is the Caddyfile without the blocks make generate writes.
func handWritten(caddy string) string {
	return regexp.MustCompile(`(?s)# begin [^\n]*\(make generate\)\n.*?# end [^\n]*\n`).ReplaceAllString(caddy, "")
}

// routeLiterals find a route in Go source: its path up to the first
// parameter, ending there, and each static part between later parameters,
// all of which a file names. A module route under a core path
// (/messages/{messageId}/previews/...) is named only with its own parts.
func routeLiterals(route string) []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, part := range regexp.MustCompile(`\{[^}]*\}`).Split(route, -1) {
		part = strings.TrimSuffix(part, "/")
		if part == "" {
			continue
		}
		out = append(out, regexp.MustCompile(regexp.QuoteMeta(part)+`(["/\s]|$)`))
	}
	return out
}

// caddyPath is a route as a Caddy path matcher: each parameter a wildcard.
func caddyPath(route string) string {
	return regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(route, "*")
}

func read(t *testing.T, root *os.Root, name string) string {
	t.Helper()
	raw, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestTheModuleImportRule(t *testing.T) {
	for _, tc := range []struct {
		dir, rest string
		ok        bool
	}{
		{"internal/app/features", "imports/wire", true},
		{"internal/modules/imports/wire", "imports/internal/postgres", true},
		{"internal/modules/artifacts", "imports", true},
		{"internal/modules/artifacts", "imports/importstest", true},
		{"internal/modules/artifacts", "imports/wire", false},
		{"internal/compliance", "imports", false},
		{"internal/app", "imports/wire", false},
		{"internal/app/features/featurestest", "groups/wire/wiretest", true},
		{"internal/app/features", "groups/wire/wiretest", false},
		{"internal/app", "groups/wire/wiretest", false},
		{"internal/modules/imports", "groups/wire/wiretest", false},
	} {
		if got := moduleImport(tc.dir, tc.rest) == ""; got != tc.ok {
			t.Errorf("%s importing %s: allowed %v, want %v", tc.dir, tc.rest, got, tc.ok)
		}
	}
}
