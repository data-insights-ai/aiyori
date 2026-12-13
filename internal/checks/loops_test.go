// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"sort"
	"strings"
	"testing"
)

// gates are the module package's helpers that hold a round back while
// its module is switched off (module.Open), or mark a cleanup that runs
// anyway.
var gates = []string{"Every", "Round", "Gated", "Cleanup", "Open"}

// alwaysOn is the mark of a background task that is no round of the
// module's work and runs whatever its switch says, with the reason.
const alwaysOn = "//always-on:"

// A module's background loop waits while the module is switched off:
// every task it hands to Background is a gate (module.Every, Round,
// Gated, Cleanup), a function that calls one or module.Open, a batch
// worker built on a gated function, or a call marked //always-on: with
// the reason. Without this, a new module's loop would go on working
// while an admin has its module off.
func TestEveryModulesLoopWaitsForItsSwitch(t *testing.T) {
	t.Parallel()
	root := openRoot(t)
	sources := map[string]string{}
	for _, f := range sourceFiles(t, root, ".go") {
		if f.Generated || !strings.HasPrefix(f.Path, modulesDir+"/") || strings.HasSuffix(f.Path, "_test.go") {
			continue
		}
		src, err := root.ReadFile(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		sources[f.Path] = string(src)
	}
	findings, err := ungatedLoops(sources)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Error(f)
	}
}

func TestTheLoopRule(t *testing.T) {
	const head = "package wire\n\nimport (\n\t\"context\"\n\t\"module\"\n)\n\n"
	for name, c := range map[string]struct {
		src   string
		found bool
	}{
		"a round":            {`{b} {bg}"r", module.Round(nil, "r", 1, nil)) }`, false},
		"a gated literal":    {`{b} {bg}"r", {fn} { return module.Every(ctx, 1, nil) }) }`, false},
		"a gated function":   {"{b} {bg}\"r\", loop()) }\nfunc loop() func(context.Context) error { return module.Gated(nil) }", false},
		"a gated worker":     {`{b} w := batchworker.New("w", 1, module.Gated(nil)); {bg}"w", {fn} { return w.Start(ctx) }) }`, false},
		"marked always on":   {"{b}\n\t//always-on: it refreshes public keys only\n\t{bg}\"k\", keys.Run)\n}", false},
		"an ungated loop":    {`{b} {bg}"r", {fn} { for { work(ctx) } }) }`, true},
		"an ungated worker":  {`{b} w := batchworker.New("w", 1, work); {bg}"w", {fn} { return w.Start(ctx) }) }`, true},
		"a mark without why": {"{b}\n\t//always-on:\n\t{bg}\"k\", keys.Run)\n}", true},
	} {
		src := strings.NewReplacer("{b}", "func b(core module.Core) {", "{bg}", "core.Background(", "{fn}", "func(ctx context.Context) error").Replace(c.src)
		findings, err := ungatedLoops(map[string]string{modulesDir + "/notes/wire/module.go": head + src})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(findings) > 0; got != c.found {
			t.Errorf("%s: found %v, want %v", name, findings, c.found)
		}
	}
}

// ungatedLoops are the Background calls of sources (a module's files, by
// path) whose task no gate holds back.
func ungatedLoops(sources map[string]string) ([]string, error) {
	fset := token.NewFileSet()
	byModule := map[string][]*ast.File{}
	paths := make([]string, 0, len(sources))
	for p := range sources {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		f, err := parser.ParseFile(fset, p, sources[p], parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		m, _, _ := strings.Cut(strings.TrimPrefix(p, modulesDir+"/"), "/")
		byModule[m] = append(byModule[m], f)
	}
	var out []string
	for _, files := range byModule {
		gated := gatedFuncs(files)
		for _, f := range files {
			out = append(out, ungatedIn(fset, f, gated)...)
		}
	}
	sort.Strings(out)
	return out, nil
}

// gatedFuncs are the names of a module's functions and methods whose body
// calls a gate. A task's call is matched by name within its module: a
// check, not a type checker, and narrow enough for one module's code.
func gatedFuncs(files []*ast.File) map[string]bool {
	out := map[string]bool{}
	for _, f := range files {
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil && callsGate(fn.Body) {
				out[fn.Name.Name] = true
			}
		}
	}
	return out
}

// ungatedIn reports f's Background calls that are not gated.
func ungatedIn(fset *token.FileSet, f *ast.File, gated map[string]bool) []string {
	workers := batchWorkers(f)
	marked := alwaysOnLines(fset, f)
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 || !isBackground(call.Fun) {
			return true
		}
		line := fset.Position(call.Pos()).Line
		if marked[line] || marked[line-1] || isGated(call.Args[1], gated, workers) {
			return true
		}
		out = append(out, fmt.Sprintf("%s: a background task waits for its module's switch (module.Every, Round, Gated, Cleanup "+
			"or module.Open), or says why it need not (%s <why>)", fset.Position(call.Pos()), alwaysOn))
		return true
	})
	return out
}

// isBackground is core.Background and a service's background port.
func isBackground(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	return ok && (sel.Sel.Name == "Background" || sel.Sel.Name == "background")
}

// isGated reports a task that waits for its module's switch.
func isGated(task ast.Expr, gated map[string]bool, workers map[string]ast.Expr) bool {
	switch e := task.(type) {
	case *ast.CallExpr:
		return isGate(e) || gated[calleeName(e.Fun)]
	case *ast.SelectorExpr:
		return gated[e.Sel.Name]
	case *ast.Ident:
		return gated[e.Name]
	case *ast.FuncLit:
		found := false
		ast.Inspect(e.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || found {
				return !found
			}
			name := calleeName(call.Fun)
			if isGate(call) || gated[name] {
				found = true
			} else if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Start" {
				if w, ok := sel.X.(*ast.Ident); ok && workers[w.Name] != nil {
					found = isGated(workers[w.Name], gated, nil)
				}
			}
			return !found
		})
		return found
	}
	return false
}

// batchWorkers are f's batch workers by variable, each with its round
// (batchworker.New's function).
func batchWorkers(f *ast.File) map[string]ast.Expr {
	out := map[string]ast.Expr{}
	ast.Inspect(f, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
			return true
		}
		call, ok := as.Rhs[0].(*ast.CallExpr)
		name, isIdent := as.Lhs[0].(*ast.Ident)
		if ok && isIdent && len(call.Args) >= 3 && selectorOf(call.Fun) == "batchworker.New" {
			out[name.Name] = call.Args[2]
		}
		return true
	})
	return out
}

// alwaysOnLines are the lines of f that end in a //always-on: mark with
// its reason.
func alwaysOnLines(fset *token.FileSet, f *ast.File) map[int]bool {
	out := map[int]bool{}
	for _, g := range f.Comments {
		for _, c := range g.List {
			if why, ok := strings.CutPrefix(c.Text, alwaysOn); ok && strings.TrimSpace(why) != "" {
				out[fset.Position(c.End()).Line] = true
			}
		}
	}
	return out
}

// callsGate reports a call of a gate anywhere in n.
func callsGate(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && isGate(call) {
			found = true
		}
		return !found
	})
	return found
}

// isGate is a call of module.Every, Round, Gated, Cleanup or Open.
func isGate(call *ast.CallExpr) bool {
	pkg, name, ok := strings.Cut(selectorOf(call.Fun), ".")
	return ok && pkg == "module" && slices.Contains(gates, name)
}

// selectorOf is "x.Name" of a selector on an identifier, else "".
func selectorOf(e ast.Expr) string {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	return x.Name + "." + sel.Sel.Name
}

// calleeName is the name a call calls: f of f(…) and of x.f(…).
func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}
