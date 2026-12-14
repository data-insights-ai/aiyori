// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"slices"
	"strings"
	"testing"
)

// adapterKinds are the packages under a module's internal/ that reach the
// world: HTTP in and out, the database, Redis, the job queue, the model
// providers, MCP, the sandboxes, the contract's export, the outside pages
// a module fetches (page), web push and mail (webpush, smtp), the outside
// services a module calls (giphy, google and googleapi, zoom, a search
// backend: searxng, a speech-to-text service: openai, a malware scanner:
// icap), and a role that
// drives the API (a module's Command: reset, through the API client seed).
// Every other package there is the module's domain
// (docs/adr/0001-structure.md).
var adapterKinds = []string{
	"a2a", "docker", "giphy", "google", "googleapi", "httpapi", "icap", "jobs", "llm", "mcp", "openai", "opensandbox",
	"page", "personal", "postgres", "proxy", "queue", "redis", "reset", "runfiles", "searxng", "seed", "smtp", "webpush", "zoom",
}

// infrastructure is what only an adapter imports.
var infrastructure = []string{
	"net/http", "github.com/jackc/pgx", "github.com/redis/go-redis", "github.com/riverqueue",
	goModule + "internal/api", "github.com/bds421/rho-llm", "github.com/modelcontextprotocol",
}

// A module's domain (its root package and every package under its
// internal/ that is no adapter) imports no infrastructure and none of the
// module's adapters, but other domain packages: commands build on
// answering, connectors on skills. depguard cannot name a module's own
// adapters without naming the module.
func TestAModulesDomainKnowsNoAdapter(t *testing.T) {
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".go") {
		module, kind, ok := modulePart(f.Path)
		if !ok {
			module, ok = moduleRoot(f.Path)
		}
		if !ok || slices.Contains(adapterKinds, kind) || strings.HasSuffix(f.Path, "_test.go") {
			continue
		}
		for _, imported := range imports(t, root, f.Path) {
			if problem := domainImport(module, imported); problem != "" {
				t.Errorf("%s imports %s: %s", f.Path, imported, problem)
			}
		}
	}
}

// modulePart is the module of a file under its internal/ and the kind of
// its package: the first directory on its path that is an adapter kind,
// since a part groups its own adapters under it (sandbox/opensandbox), or
// else the first directory, the part.
func modulePart(file string) (module, kind string, ok bool) {
	rest, ok := strings.CutPrefix(file, modulesDir+"/")
	if !ok {
		return "", "", false
	}
	module, rest, _ = strings.Cut(rest, "/")
	rest, ok = strings.CutPrefix(rest, "internal/")
	if !ok {
		return "", "", false
	}
	dirs := strings.Split(rest, "/")
	dirs = dirs[:len(dirs)-1]
	if len(dirs) == 0 {
		return "", "", false
	}
	for _, d := range dirs {
		if slices.Contains(adapterKinds, d) {
			return module, d, true
		}
	}
	return module, dirs[0], true
}

// moduleRoot is the module of a file of its root package.
func moduleRoot(file string) (string, bool) {
	rest, ok := strings.CutPrefix(file, modulesDir+"/")
	module, name, _ := strings.Cut(rest, "/")
	return module, ok && name != "" && !strings.Contains(name, "/")
}

// domainImport says what is wrong with module's domain importing imported.
func domainImport(module, imported string) string {
	for _, infra := range infrastructure {
		if imported == infra || strings.HasPrefix(imported, infra+"/") {
			return "infrastructure belongs to an adapter"
		}
	}
	_, kind, ok := modulePart(strings.TrimPrefix(imported, goModule) + "/x.go")
	if ok && strings.HasPrefix(imported, goModule+modulesDir+"/"+module+"/") && slices.Contains(adapterKinds, kind) {
		return "the domain defines ports; the module's adapters implement them"
	}
	return ""
}

func TestTheDomainImportRule(t *testing.T) {
	adapter := goModule + modulesDir + "/notes/internal/postgres"
	for imported, bad := range map[string]bool{
		adapter: true, "net/http/httptest": true, goModule + "internal/api": true,
		goModule + modulesDir + "/notes/internal/answering": false, goModule + "internal/apidocs": false,
		goModule + modulesDir + "/notes": false, "golang.org/x/oauth2": false,
	} {
		if got := domainImport("notes", imported) != ""; got != bad {
			t.Errorf("%s refused %t, want %t", imported, got, bad)
		}
	}
	if _, kind, ok := modulePart(modulesDir + "/notes/internal/postgres/gen/q.go"); !ok || kind != "postgres" {
		t.Errorf("a generated query is of the postgres adapter: %q %t", kind, ok)
	}
	if _, kind, ok := modulePart(modulesDir + "/notes/internal/sandbox/opensandbox/o.go"); !ok || kind != "opensandbox" {
		t.Errorf("an adapter a part groups under it is an adapter: %q %t", kind, ok)
	}
	if _, kind, ok := modulePart(modulesDir + "/notes/internal/sandbox/browser/b.go"); !ok || kind != "sandbox" {
		t.Errorf("a domain package under a part is of the part: %q %t", kind, ok)
	}
	if domainImport("notes", goModule+modulesDir+"/notes/internal/sandbox/proxy") == "" {
		t.Error("the domain imports an adapter a part groups under it")
	}
}

// A core's part (internal/<core>/<part>, no adapter and no fakes) imports
// no infrastructure and none of its core's adapters, as a module's domain
// does; depguard's core-parts-know-their-root names the same, part by part.
func TestACoresPartKnowsNoAdapter(t *testing.T) {
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".go") {
		core, ok := corePart(f.Path)
		if !ok || strings.HasSuffix(f.Path, "_test.go") {
			continue
		}
		for _, imported := range imports(t, root, f.Path) {
			if problem := partImport(core, imported); problem != "" {
				t.Errorf("%s imports %s: %s", f.Path, imported, problem)
			}
		}
	}
}

// corePart is the core of a file of one of its parts' packages: not its
// adapters, not fakes (a package ending in test), not an adapter nested in
// a part (signon/oidc).
func corePart(file string) (string, bool) {
	m := partDir.FindStringSubmatch(file)
	if m == nil || coreAdapters[m[2]] || strings.HasSuffix(m[2], "test") {
		return "", false
	}
	rest := strings.TrimPrefix(file, m[0])
	return m[1], !strings.Contains(rest, "/")
}

// partImport says what is wrong with a part of core importing imported.
func partImport(core, imported string) string {
	for _, infra := range infrastructure {
		if imported == infra || strings.HasPrefix(imported, infra+"/") {
			return "infrastructure belongs to an adapter"
		}
	}
	rest, ok := strings.CutPrefix(imported, goModule+"internal/"+core+"/")
	if !ok {
		return ""
	}
	for dir := range strings.SplitSeq(rest, "/") {
		if coreAdapters[dir] || strings.HasSuffix(dir, "test") {
			return "a part defines ports; the core's adapters implement them"
		}
	}
	return ""
}

func TestThePartImportRule(t *testing.T) {
	for imported, bad := range map[string]bool{
		goModule + "internal/identity/postgres": true, goModule + "internal/identity/signon/oidc": true,
		goModule + "internal/identity/identitytest": true, "net/http": true,
		goModule + "internal/identity": false, goModule + "internal/identity/people": false, goModule + "internal/audit": false,
	} {
		if got := partImport("identity", imported) != ""; got != bad {
			t.Errorf("%s refused %t, want %t", imported, got, bad)
		}
	}
	for file, part := range map[string]bool{
		"internal/identity/people/named.go": true, "internal/identity/signon/oidc/oidc.go": false,
		"internal/identity/postgres/users.go": false, "internal/identity/signon/signontest/flow.go": false, "internal/identity/users.go": false,
	} {
		if _, ok := corePart(file); ok != part {
			t.Errorf("%s is a part's file: %t, want %t", file, ok, part)
		}
	}
}
