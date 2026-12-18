// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// setting is an environment variable's name in an error's text.
var setting = regexp.MustCompile(`\b[A-Z][A-Z0-9]*_[A-Z0-9_]*[A-Z0-9]\b`)

// An error that names a setting is built with rho-kit's redact.Safe,
// Safef or WrapSafe: rho-kit's app.Main logs a role's fatal error
// redacted and shows only the messages marked safe (error_message), so an
// operator whose configuration Aiyori refuses learns which setting is
// wrong. errors.New and fmt.Errorf would leave them "<redacted error>".
// An annotation of a sentinel ("%w: ...") stays fmt.Errorf: it is no
// configuration error but a refusal that errors.Is matches.
func TestErrorsThatNameASettingAreSafeToLog(t *testing.T) {
	t.Parallel()
	root := openRoot(t)
	sources := map[string]string{}
	for _, f := range sourceFiles(t, root, ".go") {
		if f.Generated || strings.HasSuffix(f.Path, "_test.go") ||
			!strings.HasPrefix(f.Path, "internal/") && !strings.HasPrefix(f.Path, "cmd/") {
			continue
		}
		src, err := root.ReadFile(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		sources[f.Path] = string(src)
	}
	findings, err := unsafeSettingErrors(sources)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Error(f)
	}
}

func TestTheSafeErrorRule(t *testing.T) {
	const head = "package settings\n\nfunc f(err error) {\n"
	for name, c := range map[string]struct {
		src   string
		found bool
	}{
		"errors.New":            {`_ = errors.New("DATABASE_URL is required")`, true},
		"fmt.Errorf":            {`_ = fmt.Errorf("DATABASE_MAX_CONNS must be at most %d", 5)`, true},
		"a wrapped cause":       {`_ = fmt.Errorf("REDIS_ADDR: %w", err)`, true},
		"concatenated":          {`_ = errors.New("STORAGE_DIR" + " is required")`, true},
		"redact.Safe":           {`_ = redact.Safe("DATABASE_URL is required")`, false},
		"redact.WrapSafe":       {`_ = redact.WrapSafe("REDIS_ADDR must be host:port", err)`, false},
		"a sentinel annotation": {`_ = fmt.Errorf("%w: a visitor's erasure needs DEMO_MODE", ErrNotFound)`, false},
		"no setting":            {`_ = errors.New("the workspace has an admin")`, false},
	} {
		findings, err := unsafeSettingErrors(map[string]string{"internal/app/settings/s.go": head + c.src + "\n}\n"})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(findings) > 0; got != c.found {
			t.Errorf("%s: found %v, want %v", name, findings, c.found)
		}
	}
}

// unsafeSettingErrors are the errors.New and fmt.Errorf calls of sources
// whose text names a setting.
func unsafeSettingErrors(sources map[string]string) ([]string, error) {
	var findings []string
	for path, src := range sources {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 || !isCall(call, "errors", "New") && !isCall(call, "fmt", "Errorf") {
				return true
			}
			text, ok := literal(call.Args[0])
			if ok && !strings.HasPrefix(text, "%w") && setting.MatchString(text) {
				findings = append(findings, fmt.Sprintf("%s: %q names a setting: use redact.Safe, Safef or WrapSafe (rho-kit core/redact)",
					fset.Position(call.Pos()), text))
			}
			return true
		})
	}
	return findings, nil
}

func isCall(call *ast.CallExpr, pkg, name string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}

// literal is the text of a string literal or a sum of them.
func literal(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		l, lok := literal(e.X)
		r, rok := literal(e.Y)
		return l + r, lok && rok
	}
	return "", false
}
