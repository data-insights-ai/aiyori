// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"testing"
)

// partDir is a directory under a core whose files may build on its
// kernel: a part (internal/chat/<part>, internal/identity/<part>, internal/notify/<part>) or the
// fakes the parts' tests run on. The core's adapters are no part.
var partDir = regexp.MustCompile(`^internal/(chat|identity|notify)/([^/]+)/`)

// coreAdapters are the core's sub-packages that are no part.
var coreAdapters = map[string]bool{"httpapi": true, "postgres": true, "redis": true, "passkey": true, "oidc": true}

// A core's kernel (chat.Kernel, identity.Kernel, notify.Kernel) and its InTxAs reach
// into the core's store and transactions; only the core's own parts may,
// so everyone else goes through the services.
func TestOnlyPartsUseTheKernel(t *testing.T) {
	t.Parallel()
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".go") {
		if f.Generated {
			continue
		}
		if m := partDir.FindStringSubmatch(f.Path); m != nil && !coreAdapters[m[2]] {
			continue
		}
		src, err := root.ReadFile(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, f.Path, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && usesKernel(call) {
				t.Errorf("%s: only a core's parts use its kernel; call the services", fset.Position(call.Pos()))
			}
			return true
		})
	}
}

// usesKernel reports a call of x.Kernel() or of InTxAs.
func usesKernel(call *ast.CallExpr) bool {
	fun := call.Fun
	switch index := fun.(type) {
	case *ast.IndexExpr:
		fun = index.X
	case *ast.IndexListExpr:
		fun = index.X
	}
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		return f.Sel.Name == "Kernel" && len(call.Args) == 0 || f.Sel.Name == "InTxAs"
	case *ast.Ident:
		return f.Name == "InTxAs"
	}
	return false
}
