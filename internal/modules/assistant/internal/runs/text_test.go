// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"reflect"
	"testing"
)

func TestStorableKeepsAllATextColumnTakes(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "Grüße 👍\n\t": "Grüße 👍\n\t", "a\x00b": "a\uFFFDb", "\x00\x00": "\uFFFD\uFFFD", "a\xffb": "a\uFFFDb",
	} {
		if got := Storable(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	in := map[string]any{"to\x00": []any{"a\x00", 1.5, true, nil, map[string]any{"b": "\x00"}}}
	want := map[string]any{"to\uFFFD": []any{"a\uFFFD", 1.5, true, nil, map[string]any{"b": "\uFFFD"}}}
	if got := storableInput(in); !reflect.DeepEqual(got, want) || storableInput(nil) != nil {
		t.Errorf("input %+v, want %+v", got, want)
	}
}
