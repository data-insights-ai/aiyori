// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The READMEs of a core or a module name its files and its Go identifiers
// in code spans. A rename or a move leaves them behind unless a test reads
// them.

const readmeRule = "a README names files and Go identifiers that exist (internal/checks/readmerefs_test.go)"

// relativePath is a code span that reads as a path relative to its README:
// a folder (`gen/`), a file with an extension a source of ours has
// (`ports.go`), or segments with a slash (`wire/wiretest`). Globs and
// placeholders (`tools_*.go`, `seed/{en,de,es}.json`) do not match.
var relativePath = regexp.MustCompile(`^[A-Za-z0-9_.-]+/$|^[A-Za-z0-9_.-]+\.(go|sql|txt|json|yaml|md|ts|tsx|sh)$|^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+/?$`)

// qualified is the identifier a package path is followed by
// (chat/postgres.Store.Notify).
var qualified = regexp.MustCompile(`(\.[A-Z][A-Za-z0-9]*)+$`)

// exportedName is a code span that reads as an exported Go identifier,
// alone or as Type.Method (`Store`, `Kernel.InTx`).
var exportedName = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*(\.[A-Z][A-Za-z0-9]*)?$`)

// screaming are names in capitals: environment variables (`SECRETS_KEK`),
// protocol constants (`RUN_ERROR`) and acronyms, none of them Go.
var screaming = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// notPaths are code spans that read as paths and name something else: a
// media type, rho-kit's packages, the folder in a Mattermost export.
var notPaths = []string{"text/markdown", "realtime/centrifuge", "auth/oauth2", "auth/saml", "crypto/signing", "data/"}

// outsideNames are exported names of other systems a README names: SCIM's
// endpoints and A2A's JSON-RPC methods.
var outsideNames = []string{"ServiceProviderConfig", "ResourceTypes", "Schemas", "SendMessage", "GetTask"}

func TestReadmesNameWhatIsThere(t *testing.T) {
	root := openRoot(t)
	decls := goDecls(t, root)
	for _, f := range sourceFiles(t, root, ".md") {
		if !strings.HasPrefix(f.Path, "internal/") || path.Base(f.Path) != "README.md" {
			continue
		}
		body, err := fs.ReadFile(root.FS(), f.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range codeSpan.FindAllStringSubmatch(string(body), -1) {
			if problem := decls.readmeSpan(root.FS(), f.Path, m[1]); problem != "" {
				t.Errorf("%s names %s, %s: %s", f.Path, m[1], problem, readmeRule)
			}
		}
	}
}

// readmeSpan says what is wrong with a code span of readme.
func (d declarations) readmeSpan(fsys fs.FS, readme, span string) string {
	if p := qualified.ReplaceAllString(span, ""); p != span && relativePath.MatchString(p) && !hasRoot(p) {
		// httpapi/moduletools.Client: the identifier is of that package.
		dir := foundFrom(fsys, path.Dir(readme), p)
		if dir == "" {
			return "which is neither in its folder nor under it"
		}
		if name := strings.TrimPrefix(span, p+"."); !d.byDir[dir][name] {
			return "but package " + dir + " declares no " + name
		}
		return ""
	}
	switch {
	case relativePath.MatchString(span) && !hasRoot(span) && !slices.Contains(mcpMethods, span) && !slices.Contains(notPaths, span):
		if foundFrom(fsys, path.Dir(readme), span) == "" {
			return "which is neither in its folder nor under it"
		}
	case exportedName.MatchString(span) && !screaming.MatchString(span) && !slices.Contains(outsideNames, span):
		if module := moduleOf(readme); !d.byScope[module][span] && !d.byScope[""][span] {
			return "but no Go code of its module or the core declares it"
		}
	}
	return ""
}

// moduleOf is the module a file under internal/modules belongs to, or ""
// for any other file: the core.
func moduleOf(file string) string {
	rest, ok := strings.CutPrefix(file, modulesDir+"/")
	if !ok {
		return ""
	}
	module, _, _ := strings.Cut(rest, "/")
	return module
}

// foundFrom is p in dir or the first p anywhere under it (a module's
// README names `gen/` of its internal/postgres), or "".
func foundFrom(fsys fs.FS, dir, p string) string {
	p = strings.TrimSuffix(p, "/")
	if _, err := fs.Stat(fsys, path.Join(dir, p)); err == nil {
		return path.Join(dir, p)
	}
	found := ""
	_ = fs.WalkDir(fsys, dir, func(q string, _ fs.DirEntry, err error) error {
		if err != nil || found != "" {
			return fs.SkipAll
		}
		if strings.HasSuffix(q, "/"+p) {
			found = q
		}
		return nil
	})
	return found
}

// declarations are the names the Go files under internal/ declare: a
// package, type, function, field, variable or constant as Name, a method,
// a struct's field or an interface's method also as Type.Name of its type.
// byDir holds a package's, byScope a module's or, under "", the core's
// (every package outside internal/modules).
type declarations struct {
	byDir, byScope map[string]map[string]bool
}

func goDecls(t *testing.T, root *os.Root) declarations {
	t.Helper()
	d := declarations{byDir: map[string]map[string]bool{}, byScope: map[string]map[string]bool{}}
	for _, f := range sourceFiles(t, root, ".go") {
		if !strings.HasPrefix(f.Path, "internal/") {
			continue
		}
		src, err := root.ReadFile(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f.Path, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		dir, scope := path.Dir(f.Path), moduleOf(f.Path)
		if d.byDir[dir] == nil {
			d.byDir[dir] = map[string]bool{}
		}
		if d.byScope[scope] == nil {
			d.byScope[scope] = map[string]bool{}
		}
		for _, name := range declared(parsed) {
			d.byDir[dir][name] = true
			d.byScope[scope][name] = true
		}
	}
	return d
}

// declared are the names a file declares, as declarations holds them.
func declared(file *ast.File) []string {
	names := []string{file.Name.Name}
	ast.Inspect(file, func(n ast.Node) bool {
		switch d := n.(type) {
		case *ast.FuncDecl:
			names = append(names, d.Name.Name)
			if d.Recv != nil && len(d.Recv.List) == 1 {
				names = append(names, receiver(d.Recv.List[0].Type)+"."+d.Name.Name)
			}
		case *ast.TypeSpec:
			names = append(names, d.Name.Name)
			for _, member := range members(d.Type) {
				names = append(names, d.Name.Name+"."+member)
			}
		case *ast.ValueSpec:
			for _, id := range d.Names {
				names = append(names, id.Name)
			}
		case *ast.Field:
			for _, id := range d.Names {
				names = append(names, id.Name)
			}
		}
		return true
	})
	return names
}

// receiver is the type name of a method's receiver: T of *T, T[K] or T.
func receiver(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return receiver(e.X)
	case *ast.IndexExpr:
		return receiver(e.X)
	case *ast.IndexListExpr:
		return receiver(e.X)
	case *ast.Ident:
		return e.Name
	}
	return ""
}

// members are the field names of a struct type and the method names of an
// interface type.
func members(expr ast.Expr) []string {
	var fields *ast.FieldList
	switch e := expr.(type) {
	case *ast.StructType:
		fields = e.Fields
	case *ast.InterfaceType:
		fields = e.Methods
	default:
		return nil
	}
	var out []string
	for _, f := range fields.List {
		for _, id := range f.Names {
			out = append(out, id.Name)
		}
	}
	return out
}
