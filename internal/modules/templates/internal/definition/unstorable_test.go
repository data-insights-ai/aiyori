// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// A character the database does not keep is one problem at its place,
// however often it stands there and however deep or long the names are.
func TestACharacterTheDatabaseDoesNotKeep(t *testing.T) {
	long := strings.Repeat("n", 50_000)
	for name, c := range map[string]struct{ raw, path string }{
		"in a text":        {`{"parts":[{"kind":"agent"},{"title":"a\u0000"}]}`, "/parts/1/title"},
		"in a name":        {`{"texts":{"e\u0000n":1}}`, "/texts"},
		"many":             {`{"parts":[` + strings.Repeat(`"\u0000",`, 1000) + `1]}`, "/parts/0"},
		"under a long one": {`{"parts":{"` + long + `":["\u0000","\u0000"]}}`, "/parts"},
		"deep":             {`{"parts":` + strings.Repeat("[", 5000) + `"\u0000"` + strings.Repeat("]", 5000) + `}`, ""},
	} {
		_, problems := definition.Check([]byte(c.raw), catalog())
		if len(problems) != 1 || problems[0].Code != definition.CodeRefused || len(problems[0].Path) > 200 {
			t.Errorf("%s: %d problems: %.300v", name, len(problems), problems)
			continue
		}
		if c.path != "" && problems[0].Path != c.path {
			t.Errorf("%s: at %q, want %q", name, problems[0].Path, c.path)
		}
	}
}
