// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package audit_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// The contract's AuditAction lists exactly the actions audit.go declares,
// so the API, its filter and the web app's labels miss none.
func TestTheContractListsEveryAction(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	var contract []string
	for _, v := range spec.Components.Schemas["AuditAction"].Value.Enum {
		contract = append(contract, v.(string))
	}
	var declared []string
	for _, a := range declaredActions(t) {
		declared = append(declared, a.value)
	}
	slices.Sort(contract)
	slices.Sort(declared)
	if !slices.Equal(contract, declared) {
		t.Errorf("AuditAction in api/openapi.yaml:\n%v\nactions in audit.go:\n%v", contract, declared)
	}
}

// Every action is recorded somewhere, so the contract lists no action
// nothing writes; a historic one (its const block's doc starts with
// "Historic actions") stays only for the entries recorded before.
// ChainKeyRotated is written by rho-kit's audit log itself.
func TestEveryActionHasAWriterUnlessHistoric(t *testing.T) {
	var src strings.Builder
	root := filepath.Join("..", "..")
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			src.Write(b)
			return err
		})
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	code := src.String()
	for _, a := range declaredActions(t) {
		written := strings.Contains(code, "audit."+a.name+")") || strings.Contains(code, "audit."+a.name+",") ||
			strings.Contains(code, "audit."+a.name+"\n") || strings.Contains(code, "audit."+a.name+" ") ||
			strings.Contains(code, "audit."+a.name+":") || strings.Contains(code, "audit."+a.name+"}")
		switch {
		case a.historic && written:
			t.Errorf("%s is historic but still written", a.name)
		case !a.historic && !written && a.name != "ChainKeyRotated":
			t.Errorf("%s (%s) has no writer; mark it historic if its feature is gone", a.name, a.value)
		}
	}
}

type action struct {
	name, value string
	historic    bool
}

func declaredActions(t *testing.T) []action {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "audit.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var actions []action
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		historic := gen.Doc != nil && strings.HasPrefix(gen.Doc.Text(), "Historic actions")
		for _, s := range gen.Specs {
			spec := s.(*ast.ValueSpec)
			typ, ok := spec.Type.(*ast.Ident)
			if !ok || typ.Name != "Action" || len(spec.Values) != 1 {
				continue
			}
			v, err := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			actions = append(actions, action{name: spec.Names[0].Name, value: v, historic: historic})
		}
	}
	return actions
}
