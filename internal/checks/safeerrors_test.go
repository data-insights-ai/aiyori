// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// configurationReference lists every setting, one table row each.
const configurationReference = "docs/reference/configuration.md"

var (
	// compound is a setting's name with an underscore, such as DATABASE_URL.
	compound = regexp.MustCompile(`\b[A-Z][A-Z0-9]*_[A-Z0-9_]*[A-Z0-9]\b`)
	// referenceRow is a setting's row of configurationReference.
	referenceRow = regexp.MustCompile("(?m)^\\| `([A-Z][A-Z0-9_]*)`")
	// word is an upper-case word of an error's text.
	word = regexp.MustCompile(`\b[A-Z][A-Z0-9]*\b`)
)

// An error that names a setting is built with rho-kit's redact.Safe,
// Safef or WrapSafe: rho-kit's app.Main logs a role's fatal error
// redacted and shows only the messages marked safe (error_message), so an
// operator whose configuration Aiyori refuses learns which setting is
// wrong. errors.New and fmt.Errorf would leave them "<redacted error>".
// An annotation of a sentinel ("%w: ...") stays fmt.Errorf: it is no
// configuration error but a refusal that errors.Is matches.
//
// A safe message names the setting and its rule, never its value: a
// redact.Safef format quotes nothing (%q), as a quoted argument is what
// someone typed. What the check cannot see: a %s or %v argument is not
// judged (it must be a name, a constant or a parsed number or duration),
// and a setting named by a variable (fmt.Errorf("%s ...", name)) is not
// found; review both.
func TestErrorsThatNameASettingAreSafeToLog(t *testing.T) {
	t.Parallel()
	root := openRoot(t)
	reference, err := root.ReadFile(configurationReference)
	if err != nil {
		t.Fatal(err)
	}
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
	findings, err := unsafeSettingErrors(sources, settingWords(string(reference)))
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
		"a one-word setting":    {`_ = fmt.Errorf("STORAGE must be disk or s3")`, true},
		"a quoted value":        {`_ = redact.Safef("STORAGE must be disk or s3, got %q", kind)`, true},
		"redact.Safe":           {`_ = redact.Safe("DATABASE_URL is required")`, false},
		"redact.Safef":          {`_ = redact.Safef("DATABASE_MAX_CONNS must be at most %d", 5)`, false},
		"redact.WrapSafe":       {`_ = redact.WrapSafe("REDIS_ADDR must be host:port", err)`, false},
		"a sentinel annotation": {`_ = fmt.Errorf("%w: a visitor's erasure needs DEMO_MODE", ErrNotFound)`, false},
		"no setting":            {`_ = errors.New("the workspace has an admin")`, false},
		"an acronym":            {`_ = errors.New("TLS needs a certificate")`, false},
	} {
		findings, err := unsafeSettingErrors(map[string]string{"internal/app/settings/s.go": head + c.src + "\n}\n"}, []string{"STORAGE"})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(findings) > 0; got != c.found {
			t.Errorf("%s: found %v, want %v", name, findings, c.found)
		}
	}
}

// settingWords are the settings of the configuration reference whose name
// has no underscore (STORAGE): compound finds the others.
func settingWords(reference string) []string {
	var words []string
	for _, m := range referenceRow.FindAllStringSubmatch(reference, -1) {
		if !strings.Contains(m[1], "_") {
			words = append(words, m[1])
		}
	}
	return words
}

// namesSetting reports whether text names a setting: one with an
// underscore, or one of words.
func namesSetting(text string, words []string) bool {
	return compound.MatchString(text) ||
		slices.ContainsFunc(word.FindAllString(text, -1), func(w string) bool { return slices.Contains(words, w) })
}

// unsafeSettingErrors are the errors.New and fmt.Errorf calls of sources
// whose text names a setting, and the redact.Safef calls that quote a
// value.
func unsafeSettingErrors(sources map[string]string, words []string) ([]string, error) {
	var findings []string
	for path, src := range sources {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			text, ok := literal(call.Args[0])
			switch {
			case !ok:
			case isCall(call, "redact", "Safef") && strings.Contains(text, "%q"):
				findings = append(findings, fmt.Sprintf("%s: %q quotes a value in a safe message: name the setting and its rule only",
					fset.Position(call.Pos()), text))
			case (isCall(call, "errors", "New") || isCall(call, "fmt", "Errorf")) &&
				!strings.HasPrefix(text, "%w") && namesSetting(text, words):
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
