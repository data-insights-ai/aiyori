// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strings"
	"testing"
)

// uncheckedAnswers are the test functions whose strict calls need not be
// checked, each with where its answers are checked instead.
var uncheckedAnswers = map[string]string{
	"internal/compliance/httpapi TestTheExportIsOneJSONDocumentOfTheContractsShape": "without the modules' parts the export lacks their fields; " +
		"internal/app's routes test checks the whole export",
}

// A handler test of an httpapi package checks the answers it gets against
// the contract (ADR 0003). Each call of a strict handler (its
// RequestObject an argument) names its answer and passes that name to
// apitest.Answer in the same function; a test function that serves a
// request, itself or through a helper of its package, checks through
// apitest (Answer, Validated or Routes), itself or through such a helper.
// So no test of a handler can drift from api/openapi.yaml unnoticed.
func TestHandlerTestsCheckTheContract(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for dir, funcs := range httpapiTests(t, fset) {
		for _, fn := range funcs {
			if uncheckedAnswers[dir+" "+fn.Name.Name] != "" {
				continue
			}
			for _, line := range uncheckedCalls(fset, fn) {
				t.Errorf("%s:%d: %s does not pass the answer of this operation to apitest.Answer", dir, line, fn.Name.Name)
			}
		}
		calls, checks := reaches(funcs, servesRequest), reaches(funcs, checksContract)
		for _, fn := range funcs {
			if strings.HasPrefix(fn.Name.Name, "Test") && fn.Recv == nil && calls[fn.Name.Name] && !checks[fn.Name.Name] {
				t.Errorf("%s: %s serves a request without apitest.Validated or Routes", dir, fn.Name.Name)
			}
		}
	}
}

// httpapiTests are the functions of the tests of each httpapi package,
// by its folder.
func httpapiTests(t *testing.T, fset *token.FileSet) map[string][]*ast.FuncDecl {
	t.Helper()
	root := openRoot(t)
	packages := map[string][]*ast.FuncDecl{}
	for _, f := range sourceFiles(t, root, ".go") {
		dir := path.Dir(f.Path)
		if !strings.HasSuffix(f.Path, "_test.go") || !strings.HasPrefix(f.Path, "internal/") || path.Base(dir) != "httpapi" {
			continue
		}
		src, err := root.ReadFile(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := parser.ParseFile(fset, f.Path, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range parsed.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				packages[dir] = append(packages[dir], fn)
			}
		}
	}
	return packages
}

// reaches is the functions whose body has a node that is, or calls a
// function of funcs (by name) that reaches one.
func reaches(funcs []*ast.FuncDecl, is func(ast.Node) bool) map[string]bool {
	out := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, fn := range funcs {
			if out[fn.Name.Name] {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if is(n) || out[calledName(n)] {
					out[fn.Name.Name], changed = true, true
				}
				return !out[fn.Name.Name]
			})
		}
	}
	return out
}

// calledName is the name of the function or method n calls, "" for none.
func calledName(n ast.Node) string {
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return ""
	}
	switch f := call.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// servesRequest: a request served.
func servesRequest(n ast.Node) bool { return calledName(n) == "ServeHTTP" }

// uncheckedCalls are the lines of fn that call a strict handler (an
// argument is its RequestObject) without naming the answer and passing
// that name to apitest.Answer in fn.
func uncheckedCalls(fset *token.FileSet, fn *ast.FuncDecl) []int {
	answered := map[string]bool{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && checksContract(call) && len(call.Args) == 2 {
			if id, ok := call.Args[1].(*ast.Ident); ok {
				answered[id.Name] = true
			}
		}
		return true
	})
	var out []int
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if ok && len(assign.Rhs) == 1 && operationCall(assign.Rhs[0]) {
			if id, ok := assign.Lhs[0].(*ast.Ident); !ok || !answered[id.Name] {
				out = append(out, fset.Position(assign.Pos()).Line)
			}
			return false
		}
		if operationCall(n) {
			out = append(out, fset.Position(n.Pos()).Line)
		}
		return true
	})
	return out
}

// operationCall: a call of a strict handler, one of whose arguments is its
// RequestObject.
func operationCall(n ast.Node) bool {
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return false
	}
	for _, arg := range call.Args {
		if lit, ok := arg.(*ast.CompositeLit); ok {
			if sel, ok := lit.Type.(*ast.SelectorExpr); ok && strings.HasSuffix(sel.Sel.Name, "RequestObject") {
				return true
			}
		}
	}
	return false
}

// checksContract: a call of apitest's checks.
func checksContract(n ast.Node) bool {
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "apitest" && (sel.Sel.Name == "Answer" || sel.Sel.Name == "Validated" || sel.Sel.Name == "Routes")
}
