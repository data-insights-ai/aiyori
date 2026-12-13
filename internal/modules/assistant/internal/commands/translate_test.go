// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package commands

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// A translation names its language by a BCP 47 tag, kept in its canonical
// form; anything else is invalid input. The flows of translations are
// tested with the module's other runs (internal/modules/assistant).
func TestATranslationTakesABCP47Tag(t *testing.T) {
	for in, want := range map[string]string{"de": "de", "en-gb": "en-GB", "es-419": "es-419"} {
		if got, err := languageOf(in); err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "und", "not a language"} {
		if _, err := languageOf(in); !errors.Is(err, assistant.ErrInvalidInput) {
			t.Errorf("%q: %v, want ErrInvalidInput", in, err)
		}
	}
}
